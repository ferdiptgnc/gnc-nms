package poller

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"

	"gncnms/internal/metrics"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
	"gncnms/internal/vendor"
)

// DialFunc opens an SNMP session ("host:port").
type DialFunc func(host string, a snmpx.Auth, timeout time.Duration) (snmpx.Client, error)

// Result is one device poll.
type Result struct {
	DeviceID, TenantID int64
	At                 time.Time
	ICMPOK, SNMPOK     bool
	SNMPEnabled        bool
	RTTms, Loss        float64
	Sys                vendor.System
	Identity           vendor.Identity
	Ifaces             []IfStat
	Readings           []vendor.Reading
	Duration           time.Duration
	Err                string
}

// PollDevice pings the device and, when auth is non-nil, reads SNMP system,
// interface and vendor health data.
func PollDevice(ctx context.Context, d store.Device, auth *snmpx.Auth, dial DialFunc, ping Pinger) Result {
	start := time.Now()
	r := Result{DeviceID: d.ID, TenantID: d.TenantID, At: start, SNMPEnabled: auth != nil, Loss: 1}
	var errs []string
	if ping != nil {
		rtt, loss, err := ping.Ping(ctx, d.IP, 3)
		if err != nil {
			errs = append(errs, "icmp: "+err.Error())
		} else {
			r.RTTms, r.Loss = rtt, loss
			r.ICMPOK = loss < 1
		}
	}
	if auth != nil && dial != nil {
		port := d.SNMPPort
		if port == 0 {
			port = 161
		}
		c, err := dial(net.JoinHostPort(d.IP, strconv.Itoa(port)), *auth, 5*time.Second)
		if err != nil {
			errs = append(errs, "snmp: "+err.Error())
		} else {
			defer c.Close()
			sys, err := vendor.ReadSystem(ctx, c)
			if err != nil {
				errs = append(errs, "snmp: "+err.Error())
			} else {
				r.SNMPOK, r.Sys = true, sys
				drv := vendor.Detect(sys.ObjectID, sys.Descr)
				r.Identity = drv.Identify(ctx, c, sys)
				if ifs, err := ReadInterfaces(ctx, c); err == nil {
					r.Ifaces = ifs
				} else {
					errs = append(errs, "ifmib: "+err.Error())
				}
				r.Readings = drv.Health(ctx, c)
			}
		}
	}
	if len(errs) > 0 {
		r.Err = fmt.Sprint(errs)
	}
	r.Duration = time.Since(start)
	return r
}

var readingMetric = map[string]string{
	"cpu":         "gnc_cpu_percent",
	"memory":      "gnc_mem_used_percent",
	"temperature": "gnc_temperature_celsius",
	"voltage":     "gnc_voltage_volts",
	"sessions":    "gnc_sessions",
}

// Samples converts a Result into time-series samples labelled by tenant and device.
func Samples(r Result) []metrics.Sample {
	base := func(extra ...string) map[string]string {
		m := map[string]string{"tenant": strconv.FormatInt(r.TenantID, 10), "device": strconv.FormatInt(r.DeviceID, 10)}
		for i := 0; i+1 < len(extra); i += 2 {
			m[extra[i]] = extra[i+1]
		}
		return m
	}
	ts := r.At
	out := []metrics.Sample{
		{Name: "gnc_icmp_loss_ratio", Labels: base(), Value: r.Loss, TS: ts},
		{Name: "gnc_poll_duration_ms", Labels: base(), Value: float64(r.Duration.Milliseconds()), TS: ts},
	}
	if r.ICMPOK {
		out = append(out, metrics.Sample{Name: "gnc_icmp_rtt_ms", Labels: base(), Value: r.RTTms, TS: ts})
	}
	if r.SNMPOK {
		out = append(out, metrics.Sample{Name: "gnc_uptime_seconds", Labels: base(), Value: float64(r.Sys.Uptime) / 100, TS: ts})
	}
	for _, i := range r.Ifaces {
		l := func() map[string]string { return base("ifindex", strconv.Itoa(i.Index)) }
		up := 0.0
		if i.Oper == 1 {
			up = 1
		}
		out = append(out,
			metrics.Sample{Name: "gnc_if_in_octets_total", Labels: l(), Value: float64(i.InOctets), TS: ts},
			metrics.Sample{Name: "gnc_if_out_octets_total", Labels: l(), Value: float64(i.OutOctets), TS: ts},
			metrics.Sample{Name: "gnc_if_in_errors_total", Labels: l(), Value: float64(i.InErrors), TS: ts},
			metrics.Sample{Name: "gnc_if_out_errors_total", Labels: l(), Value: float64(i.OutErrors), TS: ts},
			metrics.Sample{Name: "gnc_if_in_discards_total", Labels: l(), Value: float64(i.InDiscards), TS: ts},
			metrics.Sample{Name: "gnc_if_out_discards_total", Labels: l(), Value: float64(i.OutDiscards), TS: ts},
			metrics.Sample{Name: "gnc_if_oper_up", Labels: l(), Value: up, TS: ts},
		)
	}
	for _, rd := range r.Readings {
		if name, ok := readingMetric[rd.Kind]; ok {
			out = append(out, metrics.Sample{Name: name, Labels: base("sensor", rd.Index, "descr", rd.Descr), Value: rd.Value, TS: ts})
		}
	}
	return out
}
