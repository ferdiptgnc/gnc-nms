// Package alerting turns poll outcomes into alerts: a condition must hold
// for the rule's ForSeconds before it fires, each (rule, subject) has at most
// one open alert, and alerts resolve (with a notification) when the
// condition clears. Flapping and unreachable devices never fire device_down.
package alerting

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"gncnms/internal/custompoll"
	"gncnms/internal/notify"
	"gncnms/internal/poller"
	"gncnms/internal/store"
)

// SendFunc delivers a message to a tenant's channels.
type SendFunc func(ctx context.Context, tenantID, deviceID int64, m notify.Message)

// RuleCacheTTL bounds how stale the per-tenant rule cache may be.
var RuleCacheTTL = 30 * time.Second

type openAlert struct {
	id, deviceID, ruleID int64
	started              time.Time
	label                string
}

type cachedRules struct {
	rules []store.Rule
	at    time.Time
}

// Engine evaluates rules. HandleOutcome, HandleCustom and HandlePools are
// safe for concurrent use across devices (no scheduler or collector runs one
// device twice at once); for one device they touch disjoint rules,
// poller_value rules being HandleCustom's alone and dhcp_pool_usage rules
// HandlePools' alone.
type Engine struct {
	st   *store.Store
	send SendFunc
	log  *slog.Logger

	mu      sync.Mutex
	pending map[string]time.Time
	open    map[string]openAlert
	prev    map[int64]poller.Result
	rules   map[int64]cachedRules
}

// New builds an engine. send receives every notification; use
// Async(ChannelSender(st, log)) in production.
func New(st *store.Store, send SendFunc, log *slog.Logger) *Engine {
	if log == nil {
		log = slog.Default()
	}
	return &Engine{st: st, send: send, log: log,
		pending: map[string]time.Time{}, open: map[string]openAlert{},
		prev: map[int64]poller.Result{}, rules: map[int64]cachedRules{}}
}

func key(ruleID int64, subject string) string { return strconv.FormatInt(ruleID, 10) + "|" + subject }

// Load rebuilds the open-alert index from the database (call at start-up).
// Alerts whose rule was deleted are resolved.
func (e *Engine) Load(ctx context.Context) error {
	as, err := e.st.Alerts.OpenAll(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, a := range as {
		if a.RuleID == nil || a.DeviceID == nil {
			_, _ = e.st.Alerts.Resolve(ctx, a.ID, time.Now())
			continue
		}
		e.open[key(*a.RuleID, a.Subject)] = openAlert{id: a.ID, deviceID: *a.DeviceID, ruleID: *a.RuleID, started: a.StartedAt}
	}
	return nil
}

// Invalidate drops the cached rules of a tenant (call after rule edits).
func (e *Engine) Invalidate(tenantID int64) {
	e.mu.Lock()
	delete(e.rules, tenantID)
	e.mu.Unlock()
}

func (e *Engine) rulesFor(ctx context.Context, tenantID int64) []store.Rule {
	e.mu.Lock()
	c, ok := e.rules[tenantID]
	e.mu.Unlock()
	if ok && time.Since(c.at) < RuleCacheTTL {
		return c.rules
	}
	rs, err := e.st.Rules.Enabled(ctx, tenantID)
	if err != nil {
		e.log.Warn("alerting: load rules", "tenant", tenantID, "err", err)
		return c.rules
	}
	e.mu.Lock()
	e.rules[tenantID] = cachedRules{rules: rs, at: time.Now()}
	e.mu.Unlock()
	return rs
}

// HandleOutcome evaluates every enabled rule of the device's tenant.
func (e *Engine) HandleOutcome(ctx context.Context, o poller.Outcome) {
	d, at := o.Device, o.Result.At
	if at.IsZero() {
		at = time.Now()
	}
	e.mu.Lock()
	prev, hasPrev := e.prev[d.ID]
	if o.Result.SNMPOK {
		e.prev[d.ID] = o.Result
	}
	e.mu.Unlock()
	var prevPtr *poller.Result
	if hasPrev {
		prevPtr = &prev
	}

	applied := map[int64]bool{}
	for _, r := range e.rulesFor(ctx, d.TenantID) {
		if !appliesTo(r, d) {
			continue
		}
		applied[r.ID] = true
		checks, skipped := evaluate(r, o, prevPtr)
		if skipped {
			continue
		}
		seen := map[string]bool{}
		for _, c := range checks {
			seen[c.subject] = true
			if c.known {
				e.apply(ctx, r, d, c, at)
			}
		}
		// subjects that vanished (port removed) close silently
		for _, oa := range e.openFor(d.ID, func(oa openAlert, subject string) bool { return oa.ruleID == r.ID && !seen[subject] }) {
			e.closeSilently(ctx, oa, at)
		}
	}
	// rules disabled, deleted or re-scoped away from this device close silently
	for _, oa := range e.openFor(d.ID, func(oa openAlert, _ string) bool { return !applied[oa.ruleID] }) {
		e.closeSilently(ctx, oa, at)
	}
}

// HandleCustom evaluates the poller_value rules for one custom poller run on
// one device. A failed run changes nothing; rows that vanished close their
// alerts silently. Rules for other pollers are left alone.
func (e *Engine) HandleCustom(ctx context.Context, o custompoll.Outcome) {
	if o.Result.Err != nil {
		return
	}
	d, at := o.Device, o.At
	if at.IsZero() {
		at = time.Now()
	}
	for _, r := range e.rulesFor(ctx, d.TenantID) {
		if r.Kind != KindPollerValue || r.Params.Poller != o.Poller.Key || !appliesTo(r, d) {
			continue
		}
		seen := map[string]bool{}
		for _, c := range pollerChecks(r, o.Poller, d, o.Result.Rows) {
			seen[c.subject] = true
			if c.known {
				e.apply(ctx, r, d, c, at)
			}
		}
		for _, oa := range e.openFor(d.ID, func(oa openAlert, subject string) bool { return oa.ruleID == r.ID && !seen[subject] }) {
			e.closeSilently(ctx, oa, at)
		}
	}
}

// ReconcilePollers closes, silently, every open poller_value alert whose
// poller no longer runs on its device. active maps a device ID to the keys
// of the pollers assigned to it now; the custom-poll scheduler reports it
// on every rebuild, so alerts of a deleted, disabled or reassigned poller,
// or of a disabled device, do not stay open forever.
func (e *Engine) ReconcilePollers(ctx context.Context, active map[int64]map[string]bool, at time.Time) {
	prefix := KindPollerValue + ":"
	e.mu.Lock()
	var stale []keyed
	for k, oa := range e.open {
		_, subject, _ := cutKey(k)
		rest, ok := strings.CutPrefix(subject, prefix)
		if !ok {
			continue
		}
		_, rest, _ = strings.Cut(rest, ":") // device id
		pollerKey, _, _ := strings.Cut(rest, ":")
		if !active[oa.deviceID][pollerKey] {
			stale = append(stale, keyed{oa, k})
		}
	}
	e.mu.Unlock()
	for _, oa := range stale {
		e.closeSilently(ctx, oa, at)
	}
}

type keyed struct {
	openAlert
	k string
}

func (e *Engine) openFor(deviceID int64, match func(openAlert, string) bool) []keyed {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []keyed
	for k, oa := range e.open {
		if oa.deviceID != deviceID {
			continue
		}
		_, subject, _ := cutKey(k)
		if match(oa, subject) {
			out = append(out, keyed{oa, k})
		}
	}
	return out
}

func cutKey(k string) (string, string, bool) {
	for i := 0; i < len(k); i++ {
		if k[i] == '|' {
			return k[:i], k[i+1:], true
		}
	}
	return k, "", false
}

func (e *Engine) closeSilently(ctx context.Context, oa keyed, at time.Time) {
	if _, err := e.st.Alerts.Resolve(ctx, oa.id, at); err != nil {
		e.log.Warn("alerting: resolve", "alert", oa.id, "err", err)
		return
	}
	e.mu.Lock()
	delete(e.open, oa.k)
	e.mu.Unlock()
}

func (e *Engine) apply(ctx context.Context, r store.Rule, d store.Device, c check, at time.Time) {
	k := key(r.ID, c.subject)
	e.mu.Lock()
	oa, isOpen := e.open[k]
	since, isPending := e.pending[k]
	if !c.firing {
		delete(e.pending, k)
	}
	e.mu.Unlock()

	if !c.firing {
		if !isOpen {
			return
		}
		if _, err := e.st.Alerts.Resolve(ctx, oa.id, at); err != nil {
			e.log.Warn("alerting: resolve", "alert", oa.id, "err", err)
			return
		}
		e.mu.Lock()
		delete(e.open, k)
		e.mu.Unlock()
		m := resolvedMessage(r, d, c.label, oa.started, at)
		_ = e.st.Events.Add(ctx, d.TenantID, &d.ID, "alert_resolved", m.Title)
		e.send(ctx, d.TenantID, d.ID, m)
		_ = e.st.Alerts.MarkNotified(ctx, oa.id, at)
		return
	}

	if isOpen {
		return
	}
	if !isPending {
		since = at
		e.mu.Lock()
		e.pending[k] = at
		e.mu.Unlock()
	}
	if at.Sub(since) < secondsDur(r.Params.ForSeconds) {
		return
	}
	m := firingMessage(r, d, c, at)
	ruleID, devID := r.ID, d.ID
	a, created, err := e.st.Alerts.Open(ctx, store.Alert{TenantID: d.TenantID, RuleID: &ruleID, DeviceID: &devID, PortID: c.portID,
		Subject: c.subject, Severity: r.Severity, Title: m.Title, Details: m.Body, StartedAt: since})
	if err != nil {
		e.log.Warn("alerting: open alert", "rule", r.ID, "subject", c.subject, "err", err)
		return
	}
	e.mu.Lock()
	delete(e.pending, k)
	e.open[k] = openAlert{id: a.ID, deviceID: d.ID, ruleID: r.ID, started: a.StartedAt, label: c.label}
	e.mu.Unlock()
	if !created {
		return
	}
	_ = e.st.Events.Add(ctx, d.TenantID, &d.ID, "alert_fired", m.Title)
	e.send(ctx, d.TenantID, d.ID, m)
	_ = e.st.Alerts.MarkNotified(ctx, a.ID, at)
}

// ChannelSender delivers to the tenant's enabled channels and records each
// failed channel as a notify_failed event on the device's event log.
func ChannelSender(st *store.Store, log *slog.Logger) SendFunc {
	if log == nil {
		log = slog.Default()
	}
	return func(ctx context.Context, tenantID, deviceID int64, m notify.Message) {
		rows, err := st.Channels.EnabledForTenant(ctx, tenantID)
		if err != nil {
			log.Warn("notify: load channels", "tenant", tenantID, "err", err)
			return
		}
		var dev *int64
		if deviceID != 0 {
			dev = &deviceID
		}
		fail := func(c store.Channel, err error) {
			_ = st.Events.Add(context.WithoutCancel(ctx), tenantID, dev, "notify_failed",
				fmt.Sprintf("Notifikasi ke %s (%s) gagal: %v", c.Name, c.Kind, err))
		}
		var chans []notify.Channel
		var meta []store.Channel
		for _, c := range rows {
			ch, err := notify.Build(c.Kind, c.Config)
			if err != nil {
				fail(c, err)
				continue
			}
			chans = append(chans, ch)
			meta = append(meta, c)
		}
		for i, err := range notify.Dispatch(ctx, chans, m) {
			if err != nil {
				fail(meta[i], err)
			}
		}
	}
}

// Async runs send in the background so pollers never wait on a channel.
func Async(send SendFunc) SendFunc {
	return func(ctx context.Context, tenantID, deviceID int64, m notify.Message) {
		go send(context.WithoutCancel(ctx), tenantID, deviceID, m)
	}
}
