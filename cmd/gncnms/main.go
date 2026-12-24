// Command gncnms is the GNC NMS server.
//
//	gncnms migrate   apply database migrations and exit
//	gncnms server    run API, web UI, poller and alert engine
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // GNC_TIMEZONE must work on hosts without zoneinfo

	"gncnms/internal/alerting"
	"gncnms/internal/api"
	"gncnms/internal/auth"
	"gncnms/internal/availability"
	"gncnms/internal/clients"
	"gncnms/internal/config"
	"gncnms/internal/custompoll"
	"gncnms/internal/db"
	"gncnms/internal/discovery"
	"gncnms/internal/forecast"
	"gncnms/internal/metrics"
	"gncnms/internal/mib"
	"gncnms/internal/neighbors"
	"gncnms/internal/notify"
	"gncnms/internal/poller"
	"gncnms/internal/pollerpack"
	"gncnms/internal/secret"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/web"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: gncnms <server|migrate>")
		os.Exit(2)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch os.Args[1] {
	case "migrate":
		err = migrate(ctx, log)
	case "server":
		err = server(ctx, log)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		os.Exit(2)
	}
	if err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func migrate(ctx context.Context, log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	log.Info("migrations applied")
	return nil
}

// collectAndAnnounce collects a polled device's neighbours, then publishes a
// device event, so that an open page reads them again. The poll's own events
// come before the neighbours are stored, and a healthy device has none.
func collectAndAnnounce(ctx context.Context, id int64, collect func(context.Context, int64) error,
	find func(context.Context, int64) (store.Device, error), publish func(api.Event)) error {
	if err := collect(ctx, id); err != nil {
		return err
	}
	d, err := find(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil // deleted meanwhile
	}
	if err != nil {
		return err
	}
	publish(api.Event{Type: "device", TenantID: d.TenantID, Data: map[string]any{"id": d.ID}})
	return nil
}

func server(ctx context.Context, log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	box, err := secret.New(cfg.SecretKey)
	if err != nil {
		return err
	}
	st := store.New(pool, box)
	if err := api.Bootstrap(ctx, st, cfg.AdminEmail, cfg.AdminPassword); err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	}
	if n, _ := st.Users.Count(ctx); n == 0 {
		log.Warn("no users yet: set GNC_ADMIN_EMAIL and GNC_ADMIN_PASSWORD to create the first platform admin")
	}

	notify.AllowNetworks(cfg.NotifyAllowNets)
	vm := metrics.NewVM(cfg.VMURL)
	hub := api.NewHub()
	deliver := alerting.Async(alerting.ChannelSender(st, log))
	engine := alerting.New(st, func(ctx context.Context, tenantID, deviceID int64, m notify.Message) {
		hub.Publish(api.Event{Type: "alert", TenantID: tenantID, Data: m})
		deliver(ctx, tenantID, deviceID, m)
	}, log)
	if err := engine.Load(ctx); err != nil {
		return fmt.Errorf("load open alerts: %w", err)
	}

	holder := &mib.Holder{}
	if srcs, err := st.Mibs.Sources(ctx); err != nil {
		log.Warn("mib: load uploaded modules", "err", err)
	} else {
		for module, err := range holder.Rebuild(srcs) {
			log.Warn("mib: module not loaded", "module", module, "err", err)
		}
	}
	// Builtin poller packs are synced before the scheduler loads pollers. A
	// broken pack is logged and the app runs without packs.
	packs, err := pollerpack.Load()
	if err != nil {
		log.Error("poller packs not loaded", "err", err)
		packs = nil
	} else if res, err := pollerpack.Sync(ctx, st.Pollers, packs, log); err != nil {
		log.Error("poller packs not synced", "err", err)
	} else {
		log.Info("poller packs synced", "created", len(res.Created), "upgraded", len(res.Upgraded), "skipped", len(res.Skipped))
	}
	csched := custompoll.NewScheduler(custompoll.Deps{Store: st, Writer: vm, Dial: snmpx.Dial, Log: log,
		Workers: cfg.CustomWorkers, MaxSeries: cfg.PollerMaxSeries,
		OnRun: func(o custompoll.Outcome) {
			engine.HandleCustom(ctx, o)
			if err := clients.Feed(ctx, st, o); err != nil {
				log.Warn("clients: feed", "device", o.Device.ID, "poller", o.Poller.Key, "err", err)
			}
		},
		OnAssign: func(a map[int64]map[string]bool) { engine.ReconcilePollers(ctx, a, time.Now()) }})

	sched := poller.NewScheduler(poller.Deps{Store: st, Writer: vm, Dial: snmpx.Dial, Ping: poller.NewICMP(), Log: log},
		cfg.PollInterval, cfg.PollWorkers)
	recorder := availability.NewRecorder(st, cfg.PollInterval, cfg.Timezone, log)
	sched.OnCycle = func(at time.Time) { recorder.Beat(ctx, at) }
	sched.OnResult = func(o poller.Outcome) {
		engine.HandleOutcome(ctx, o)
		recorder.Observe(ctx, o.Device, o.State.Confirmed, o.State.Reason, o.Result.At)
		recorder.Beat(ctx, o.Result.At)
		// Custom pollers are assigned by vendor and model, which the first
		// successful poll fills in: reassign now instead of at the next
		// periodic rebuild.
		if o.Result.SNMPOK && (o.Result.Identity.Vendor != o.Device.Vendor || o.Result.Identity.Model != o.Device.Model) {
			csched.Invalidate()
		}
		if len(o.Events) > 0 || o.Device.Status != o.State.Status {
			hub.Publish(api.Event{Type: "device", TenantID: o.Device.TenantID, Data: map[string]any{
				"id": o.Device.ID, "hostname": o.Device.Hostname, "ip": o.Device.IP,
				"status": o.State.Status, "status_reason": o.State.Reason, "at": o.Result.At,
			}})
		}
	}
	collector := &clients.Collector{Store: st, Writer: vm, Dial: clients.DialRouterOS, Log: log,
		OnPools: func(o clients.PoolOutcome) { engine.HandlePools(ctx, o) },
		OnPass:  func(eligible map[int64]bool) { engine.ReconcilePools(ctx, eligible, time.Now()) }}
	neighborCollector := neighbors.NewCollector(neighbors.Deps{Store: st, DialSNMP: snmpx.Dial,
		DialRouter: clients.DialRouterOS, Log: log}, cfg.TopologyInterval, 4)
	// Its 30-day queries over a big tenant's ports outlast a chart's timeout.
	forecaster := forecast.NewJob(st, metrics.NewVMWithTimeout(cfg.VMURL, 2*time.Minute), cfg.Timezone, log)
	runner := &discovery.Runner{Store: st, Probe: discovery.SNMPProbe(161, 2*time.Second), Log: log}

	srv := &api.Server{
		Timezone: cfg.Timezone,
		Store:    st, Sessions: auth.NewSessions(pool), Graph: vm, Hub: hub, Static: web.Dist(), Log: log,
		ForecastInterval: cfg.ForecastInterval,
		RunForecast:      func(context.Context) error { forecaster.Kick(); return nil },
		PollNow: func(pctx context.Context, id int64) error {
			_, err := sched.PollNow(pctx, id)
			// Neighbours follow in the background, until the app shuts down.
			go func() {
				err := collectAndAnnounce(ctx, id, neighborCollector.CollectDevice, st.Devices.ByID, hub.Publish)
				if err != nil && ctx.Err() == nil {
					log.Warn("neighbors: collect", "device", id, "err", err)
				}
			}()
			return err
		},
		Discover: func(job store.DiscoveryJob) {
			go func() {
				if err := runner.Execute(context.Background(), job); err != nil {
					log.Warn("discovery", "job", job.ID, "err", err)
				}
			}()
		},
		CollectNow:     collector.CollectNow,
		RulesChanged:   engine.Invalidate,
		PollersChanged: csched.Invalidate,
		DeviceRemoved:  func(ctx context.Context, id int64) { recorder.Removed(ctx, id, time.Now()) },
		SNMP: func(ctx context.Context, d store.Device) (snmpx.Client, error) {
			return custompoll.DialDevice(ctx, st, snmpx.Dial, d)
		},
		MIB:       holder,
		Templates: pollerpack.Templates(packs),
	}
	hs := &http.Server{Addr: cfg.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}

	// Both before polling: the first beat turns the downtime before this start
	// into a gap, and the backfill must not race live observations.
	recorder.Beat(ctx, time.Now())
	recorder.Start(ctx)
	go sched.Run(ctx)
	go forecaster.Run(ctx, cfg.ForecastInterval)
	go csched.Run(ctx)
	go collector.Run(ctx)
	go neighborCollector.Run(ctx)
	go clients.RunPurge(ctx, st, cfg.ClientRetention, 24*time.Hour, log)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Info("GNC NMS listening", "addr", cfg.Listen, "poll_interval", cfg.PollInterval, "workers", cfg.PollWorkers,
		"custom_workers", cfg.CustomWorkers)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
