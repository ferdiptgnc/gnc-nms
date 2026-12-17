package status

import (
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func kinds(evs []Event) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.Kind)
	}
	return out
}

func has(evs []Event, k string) bool {
	for _, e := range evs {
		if e.Kind == k {
			return true
		}
	}
	return false
}

type run struct {
	cfg Config
	st  State
	all []Event
}

func (r *run) obs(o Observation) []Event {
	var evs []Event
	r.st, evs = Next(r.cfg, r.st, o)
	r.all = append(r.all, evs...)
	return evs
}

func up(at time.Time) Observation   { return Observation{At: at, ICMPOK: true, SNMPOK: true, SNMPEnabled: true, Uptime: 100000} }
func down(at time.Time) Observation { return Observation{At: at, SNMPEnabled: true} }

func TestConfirmDown(t *testing.T) {
	r := &run{cfg: DefaultConfig()}
	r.obs(up(t0))
	if r.st.Status != Up {
		t.Fatalf("status %s", r.st.Status)
	}
	e1 := r.obs(down(t0.Add(time.Minute)))
	if r.st.Status != Warning || !has(e1, "became_warning") {
		t.Fatalf("after 1 fail: %s %v", r.st.Status, kinds(e1))
	}
	r.obs(down(t0.Add(2 * time.Minute)))
	if r.st.Status != Warning {
		t.Fatalf("after 2 fails: %s", r.st.Status)
	}
	e3 := r.obs(down(t0.Add(3 * time.Minute)))
	if r.st.Status != Down || !has(e3, "became_down") {
		t.Fatalf("after 3 fails: %s %v", r.st.Status, kinds(e3))
	}
	e4 := r.obs(down(t0.Add(4 * time.Minute)))
	if has(e4, "became_down") {
		t.Fatal("became_down must fire once")
	}
	if r.st.Reason != "no_response" {
		t.Fatalf("reason %q", r.st.Reason)
	}
}

func TestRecoverEmitsUp(t *testing.T) {
	r := &run{cfg: Config{DownAfter: 1, FlapChanges: 4, FlapWindow: 15 * time.Minute, FlapCalm: 15 * time.Minute}}
	r.obs(up(t0))
	r.obs(down(t0.Add(time.Minute)))
	e := r.obs(up(t0.Add(2 * time.Minute)))
	if r.st.Status != Up || !has(e, "became_up") {
		t.Fatalf("recover: %s %v", r.st.Status, kinds(e))
	}
}

func TestUpWhenOnlyOneProbeAnswers(t *testing.T) {
	r := &run{cfg: DefaultConfig()}
	r.obs(Observation{At: t0, ICMPOK: false, SNMPOK: true, SNMPEnabled: true, Uptime: 5})
	if r.st.Status != Up || r.st.Reason != "icmp_failed" {
		t.Fatalf("icmp blocked: %s %q", r.st.Status, r.st.Reason)
	}
	r.obs(Observation{At: t0.Add(time.Minute), ICMPOK: true, SNMPOK: false, SNMPEnabled: true})
	if r.st.Status != Up || r.st.Reason != "snmp_failed" {
		t.Fatalf("snmp failing: %s %q", r.st.Status, r.st.Reason)
	}
	r.obs(Observation{At: t0.Add(2 * time.Minute), ICMPOK: true})
	if r.st.Status != Up || r.st.Reason != "" {
		t.Fatalf("ping-only device: %s %q", r.st.Status, r.st.Reason)
	}
}

func TestRebootDetected(t *testing.T) {
	r := &run{cfg: DefaultConfig()}
	o := up(t0)
	o.Uptime = 5000
	r.obs(o)
	o2 := up(t0.Add(time.Minute))
	o2.Uptime = 30
	e := r.obs(o2)
	if !has(e, "rebooted") || r.st.Status != Up {
		t.Fatalf("reboot: %s %v", r.st.Status, kinds(e))
	}
}

func TestFlapping(t *testing.T) {
	cfg := Config{DownAfter: 1, FlapChanges: 4, FlapWindow: 15 * time.Minute, FlapCalm: 15 * time.Minute}
	r := &run{cfg: cfg}
	r.obs(up(t0))
	at := t0
	var lastEvs []Event
	for i := 0; i < 5; i++ { // 5 confirmed transitions, 2 minutes apart
		at = at.Add(2 * time.Minute)
		if i%2 == 0 {
			lastEvs = r.obs(down(at))
		} else {
			lastEvs = r.obs(up(at))
		}
	}
	if r.st.Status != Flapping || !has(lastEvs, "flapping_start") {
		t.Fatalf("expected flapping: %s %v", r.st.Status, kinds(lastEvs))
	}
	if has(lastEvs, "became_down") {
		t.Fatal("flapping transition must not emit became_down")
	}
	// keep flapping a bit: no became_* events
	at = at.Add(time.Minute)
	if e := r.obs(up(at)); has(e, "became_up") || has(e, "became_down") {
		t.Fatalf("became_* during flapping: %v", kinds(e))
	}
	// stable up for 15 minutes ends flapping
	var endEvs []Event
	for i := 0; i < 16; i++ {
		at = at.Add(time.Minute)
		endEvs = append(endEvs, r.obs(up(at))...)
	}
	if r.st.Status != Up || !has(endEvs, "flapping_end") {
		t.Fatalf("flapping should end: %s %v", r.st.Status, kinds(endEvs))
	}
}

func TestParentDownGivesUnreachable(t *testing.T) {
	r := &run{cfg: DefaultConfig()}
	r.obs(up(t0))
	for i := 1; i <= 4; i++ {
		o := down(t0.Add(time.Duration(i) * time.Minute))
		o.ParentDown = true
		r.obs(o)
	}
	if r.st.Status != Unreachable || r.st.Reason != "parent_down" {
		t.Fatalf("status %s %q", r.st.Status, r.st.Reason)
	}
	if has(r.all, "became_down") || !has(r.all, "unreachable") {
		t.Fatalf("events %v", kinds(r.all))
	}
	// parent recovers but child still dead → now it is really down
	e := r.obs(down(t0.Add(5 * time.Minute)))
	if r.st.Status != Down || !has(e, "became_down") {
		t.Fatalf("after parent recovery: %s %v", r.st.Status, kinds(e))
	}
}
