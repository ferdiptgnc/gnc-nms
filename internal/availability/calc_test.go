package availability

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"gncnms/internal/store"
)

var wib = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		panic(err)
	}
	return loc
}()

// at parses a WIB wall-clock time.
func at(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, wib)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

func period(dev int64, status, start, end string) store.Period {
	p := store.Period{DeviceID: &dev, Hostname: "sw" + string(rune('0'+dev)), Status: status, StartedAt: at(start)}
	if end != "" {
		e := at(end)
		p.EndedAt = &e
	}
	return p
}

func month(t *testing.T, m string) (time.Time, time.Time) {
	t.Helper()
	from, to, _, err := MonthBounds(m, wib)
	if err != nil {
		t.Fatal(err)
	}
	return from, to
}

func gap(start, end string) [2]time.Time { return [2]time.Time{at(start), at(end)} }

func pctIs(t *testing.T, p *float64, want float64) {
	t.Helper()
	if p == nil {
		t.Fatalf("pct = nil, want %v", want)
	}
	if d := *p - want; d > 1e-9 || d < -1e-9 {
		t.Fatalf("pct = %v, want %v", *p, want)
	}
}

func TestDaySplitAtLocalMidnight(t *testing.T) {
	from, to := month(t, "2026-12")
	p := []store.Period{period(1, "down", "2026-12-10 23:30", "2026-12-11 00:30")}
	d := Devices(p, nil, from, to, at("2026-12-20 00:00"), wib, 99.5)
	if len(d) != 1 || len(d[0].Days) != 31 {
		t.Fatalf("got %+v", d)
	}
	a, b := d[0].Days[9], d[0].Days[10]
	if a.Date != "2026-12-10" || a.Down != 1800 || b.Date != "2026-12-11" || b.Down != 1800 {
		t.Fatalf("days: %+v %+v", a, b)
	}
	if d[0].DownS != 3600 || d[0].UnreachS != 0 {
		t.Fatalf("month: down %d unreach %d", d[0].DownS, d[0].UnreachS)
	}
}

func TestMonthEndSplit(t *testing.T) {
	from, to := month(t, "2026-12")
	p := []store.Period{period(1, "down", "2026-12-31 23:00", "2027-01-01 01:00")}
	d := Devices(p, nil, from, to, at("2027-01-05 00:00"), wib, 99.5)
	if d[0].DownS != 3600 || d[0].Days[30].Down != 3600 {
		t.Fatalf("down = %d, last day %+v", d[0].DownS, d[0].Days[30])
	}
}

func TestTodayClippedToNow(t *testing.T) {
	from, to := month(t, "2026-12")
	p := []store.Period{period(1, "up", "2026-12-01 00:00", "")}
	d := Devices(p, nil, from, to, at("2026-12-23 12:00"), wib, 99.5)
	today := d[0].Days[22]
	if today.Up+today.Down+today.Unreach != 12*3600 || today.State != "ok" {
		t.Fatalf("today: %+v", today)
	}
	for _, day := range d[0].Days[23:] {
		if day.State != "none" || day.Pct != nil || day.Up != 0 {
			t.Fatalf("future day: %+v", day)
		}
	}
}

// An open period that is down counts up to now, not to the month's end.
func TestOpenDownPeriodAtNow(t *testing.T) {
	from, to := month(t, "2026-12")
	p := []store.Period{period(1, "unreachable", "2026-12-23 10:00", "")}
	now := at("2026-12-23 12:00")
	d := Devices(p, nil, from, to, now, wib, 99.5)
	if d[0].UnreachS != 7200 || d[0].DownS != 0 {
		t.Fatalf("unreach %d down %d", d[0].UnreachS, d[0].DownS)
	}
	pctIs(t, d[0].Achieved, 0)
	if got := Tenant(d, p, nil, from, to, now, wib, 1, "A", 99.5); got.OutageS != 7200 {
		t.Fatalf("outage %d", got.OutageS)
	}
	in := Incidents(p, nil, from, to, now, 5)
	if len(in) != 1 || in[0].DurationS != 7200 || in[0].EndedAt != nil {
		t.Fatalf("incidents: %+v", in)
	}
}

func TestGapExcluded(t *testing.T) {
	from, to := month(t, "2026-12")
	p := []store.Period{period(1, "up", "2026-12-10 00:00", "2026-12-11 00:00")}
	// Overlapping gaps count once.
	gaps := [][2]time.Time{gap("2026-12-10 02:00", "2026-12-10 03:00"), gap("2026-12-10 02:30", "2026-12-10 03:00")}
	d := Devices(p, gaps, from, to, at("2026-12-20 00:00"), wib, 99.5)
	day := d[0].Days[9]
	if day.Up != 86400-3600 || day.Down != 0 || day.Unreach != 0 {
		t.Fatalf("day: %+v", day)
	}
	pctIs(t, day.Pct, 100)
}

func TestTenantOutageUnion(t *testing.T) {
	from, to := month(t, "2026-12")
	now := at("2026-12-11 00:00")
	p := []store.Period{
		period(1, "up", "2026-12-10 00:00", "2026-12-10 10:00"),
		period(1, "down", "2026-12-10 10:00", "2026-12-10 11:00"),
		period(2, "down", "2026-12-10 10:30", "2026-12-10 11:30"),
	}
	d := Devices(p, nil, from, to, now, wib, 99.5)
	got := Tenant(d, p, nil, from, to, now, wib, 7, "PT A", 99.5)
	if got.OutageS != 5400 || got.DownS != 7200 || got.UnreachS != 0 {
		t.Fatalf("outage %d down %d unreach %d", got.OutageS, got.DownS, got.UnreachS)
	}
	day := got.Days[9]
	if day.Up != 36000 || day.Down != 7200 || day.State != "breach" {
		t.Fatalf("day: %+v", day)
	}
	pctIs(t, day.Pct, 100*36000.0/43200)
	pctIs(t, got.Achieved, 100*36000.0/43200)
	if got.TenantID != 7 || got.Name != "PT A" || got.Target != 99.5 {
		t.Fatalf("identity: %+v", got)
	}
	// A gap inside the outage is not part of it.
	gaps := [][2]time.Time{gap("2026-12-10 10:45", "2026-12-10 11:15")}
	d = Devices(p, gaps, from, to, now, wib, 99.5)
	got = Tenant(d, p, gaps, from, to, now, wib, 7, "PT A", 99.5)
	if got.OutageS != 3600 || got.DownS != 4500 {
		t.Fatalf("with gap: outage %d down %d", got.OutageS, got.DownS)
	}
}

func TestStates(t *testing.T) {
	from, to := month(t, "2026-12")
	// Of a 1000-minute day: 0, 2 (99.8%) and 10 (99.0%) minutes down.
	p := []store.Period{
		period(1, "up", "2026-12-01 00:00", "2026-12-01 16:40"),
		period(1, "down", "2026-12-02 00:00", "2026-12-02 00:02"),
		period(1, "up", "2026-12-02 00:02", "2026-12-02 16:40"),
		period(1, "down", "2026-12-03 00:00", "2026-12-03 00:10"),
		period(1, "up", "2026-12-03 00:10", "2026-12-03 16:40"),
	}
	d := Devices(p, nil, from, to, at("2026-12-10 00:00"), wib, 99.5)
	for i, want := range []string{"ok", "minor", "breach", "none"} {
		if d[0].Days[i].State != want {
			t.Errorf("day %d: %+v, want %s", i+1, d[0].Days[i], want)
		}
	}
	pctIs(t, d[0].Days[1].Pct, 99.8)
	pctIs(t, d[0].Days[2].Pct, 99)
	if d[0].Days[3].Pct != nil {
		t.Errorf("no data: pct %v", *d[0].Days[3].Pct)
	}
}

// A day exactly on target is not a breach.
func TestStateAtTarget(t *testing.T) {
	from, to := month(t, "2026-12")
	p := []store.Period{
		period(1, "down", "2026-12-01 00:00", "2026-12-01 00:01"),
		period(1, "up", "2026-12-01 00:01", "2026-12-01 03:20"),
	}
	d := Devices(p, nil, from, to, at("2026-12-10 00:00"), wib, 99.5)
	if day := d[0].Days[0]; day.State != "minor" {
		t.Fatalf("day: %+v", day)
	}
}

func TestNoDevices(t *testing.T) {
	from, to := month(t, "2026-12")
	now := at("2026-12-23 12:00")
	d := Devices(nil, nil, from, to, now, wib, 99.5)
	got := Tenant(d, nil, nil, from, to, now, wib, 1, "A", 99.5)
	if got.Achieved != nil || got.OutageS != 0 || got.DataFrom != nil || len(got.Days) != 31 {
		t.Fatalf("got %+v", got)
	}
	for _, day := range got.Days {
		if day.State != "none" || day.Pct != nil {
			t.Fatalf("day: %+v", day)
		}
	}
	// The web iterates these: empty, never null.
	for name, v := range map[string]any{"devices": d, "incidents": Incidents(nil, nil, from, to, now, 5)} {
		if b, _ := json.Marshal(v); string(b) != "[]" {
			t.Errorf("%s = %s", name, b)
		}
	}
}

func TestDevicesGroupingAndOrder(t *testing.T) {
	from, to := month(t, "2026-12")
	gone := store.Period{Hostname: "aaa", Status: "up", StartedAt: at("2026-12-01 00:00")}
	end := at("2026-12-02 00:00")
	gone.EndedAt = &end
	gone2 := gone
	gone2.StartedAt, gone2.EndedAt = end, nil
	renamed := period(1, "up", "2026-12-02 00:00", "")
	renamed.Hostname = "zzz"
	p := []store.Period{renamed, period(2, "up", "2026-12-01 00:00", ""), gone, period(1, "up", "2026-12-01 00:00", "2026-12-02 00:00"), gone2}
	d := Devices(p, nil, from, to, at("2026-12-03 00:00"), wib, 99.5)
	if len(d) != 3 || d[0].Hostname != "aaa" || d[0].DeviceID != nil || d[1].Hostname != "sw2" || d[2].Hostname != "zzz" || *d[2].DeviceID != 1 {
		t.Fatalf("got %+v", d)
	}
	if d[0].Days[1].Up != 86400 || d[2].Days[0].Up != 86400 {
		t.Fatalf("periods not grouped: %+v %+v", d[0].Days[:2], d[2].Days[:2])
	}
}

func TestDataFrom(t *testing.T) {
	from, to := month(t, "2026-12")
	now := at("2026-12-23 00:00")
	for start, want := range map[string]string{"2026-12-05 00:30": "2026-12-05", "2026-12-01 00:00": "", "2026-11-20 00:00": ""} {
		p := []store.Period{period(2, "up", "2026-12-20 00:00", ""), period(1, "up", start, "")}
		got := Tenant(Devices(p, nil, from, to, now, wib, 99.5), p, nil, from, to, now, wib, 1, "A", 99.5)
		switch {
		case want == "" && got.DataFrom != nil:
			t.Errorf("%s: data_from %s", start, *got.DataFrom)
		case want != "" && (got.DataFrom == nil || *got.DataFrom != want):
			t.Errorf("%s: data_from %v, want %s", start, got.DataFrom, want)
		}
	}
}

func TestIncidentsLongestFirst(t *testing.T) {
	from, to := month(t, "2026-12")
	now := at("2026-12-23 00:00")
	p := []store.Period{
		period(1, "down", "2026-12-02 00:00", "2026-12-02 01:00"),
		period(1, "up", "2026-12-02 01:00", ""),
		period(2, "unreachable", "2026-12-03 00:00", "2026-12-03 03:00"),
		// Starts before the month: only the part inside it counts.
		period(3, "down", "2026-11-30 20:00", "2026-12-01 02:00"),
		period(4, "down", "2026-11-01 00:00", "2026-11-01 05:00"),
	}
	p[0].Reason = "ping timeout"
	got := Incidents(p, nil, from, to, now, 2)
	if len(got) != 2 || got[0].Hostname != "sw2" || got[0].DurationS != 10800 || got[1].Hostname != "sw3" || got[1].DurationS != 7200 {
		t.Fatalf("got %+v", got)
	}
	// Real times, not the clipped ones.
	if !got[1].StartedAt.Equal(at("2026-11-30 20:00")) || !got[1].EndedAt.Equal(at("2026-12-01 02:00")) {
		t.Fatalf("times: %+v", got[1])
	}
	all := Incidents(p, nil, from, to, now, 5)
	if len(all) != 3 || all[2].Reason != "ping timeout" || all[2].Status != "down" {
		t.Fatalf("all: %+v", all)
	}
}

func TestIncidentsMergeContiguous(t *testing.T) {
	from, to := month(t, "2026-12")
	p := []store.Period{
		period(1, "down", "2026-12-02 01:00", "2026-12-02 02:00"), // out of order
		period(2, "down", "2026-12-02 01:00", "2026-12-02 01:30"), // other device
		period(1, "down", "2026-12-02 00:00", "2026-12-02 01:00"),
		period(1, "unreachable", "2026-12-02 02:00", "2026-12-02 02:10"), // other status
		period(1, "down", "2026-12-02 03:00", "2026-12-02 03:05"),        // not contiguous
	}
	p[0].Reason = "snmp timeout" // backfilled rows have no reason
	got := Incidents(p, nil, from, to, at("2026-12-23 00:00"), 10)
	if len(got) != 4 {
		t.Fatalf("got %+v", got)
	}
	m := got[0]
	if m.DurationS != 7200 || !m.StartedAt.Equal(at("2026-12-02 00:00")) || !m.EndedAt.Equal(at("2026-12-02 02:00")) || m.Reason != "snmp timeout" {
		t.Fatalf("merged: %+v", m)
	}
	if p[2].EndedAt == nil || !p[2].EndedAt.Equal(at("2026-12-02 01:00")) {
		t.Fatal("input periods were modified")
	}
}

func TestIncidentClippedByGap(t *testing.T) {
	from, to := month(t, "2026-12")
	now := at("2026-12-23 00:00")
	p := []store.Period{
		period(1, "down", "2026-12-02 00:00", "2026-12-02 03:00"),
		period(2, "down", "2026-12-03 00:00", "2026-12-03 02:00"),
		period(3, "down", "2026-12-04 00:00", "2026-12-04 01:00"),
	}
	gaps := [][2]time.Time{gap("2026-12-02 00:30", "2026-12-02 02:30"), gap("2026-12-04 00:00", "2026-12-04 01:00")}
	got := Incidents(p, gaps, from, to, now, 5)
	// sw1 drops behind sw2; sw3 was never monitored.
	if len(got) != 2 || got[0].Hostname != "sw2" || got[1].Hostname != "sw1" || got[1].DurationS != 3600 {
		t.Fatalf("got %+v", got)
	}
}

func TestMonthBoundsBadInput(t *testing.T) {
	for _, in := range []string{"2026-13", "2026-00", "2026-1", "2026-12-01", "", "abc"} {
		if _, _, _, err := MonthBounds(in, wib); err == nil {
			t.Errorf("%q: no error", in)
		}
	}
	from, to, days, err := MonthBounds("2026-02", wib)
	if err != nil || days != 28 {
		t.Fatalf("days %d, err %v", days, err)
	}
	if !from.Equal(at("2026-02-01 00:00")) || !to.Equal(at("2026-03-01 00:00")) {
		t.Fatalf("bounds %v %v", from, to)
	}
}

func TestJSONNames(t *testing.T) {
	for name, c := range map[string]struct {
		v    any
		want []string
	}{
		"day":      {Day{}, []string{"date", "up", "down", "unreach", "pct", "state"}},
		"device":   {DeviceMonth{}, []string{"device_id", "hostname", "days", "achieved", "down_s", "unreach_s"}},
		"tenant":   {TenantMonth{}, []string{"tenant_id", "name", "target", "days", "achieved", "outage_s", "down_s", "unreach_s", "data_from"}},
		"incident": {Incident{}, []string{"hostname", "status", "reason", "started_at", "ended_at", "duration_s", "clipped"}},
	} {
		b, err := json.Marshal(c.v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		if len(m) != len(c.want) {
			t.Errorf("%s: %s", name, b)
		}
		for _, k := range c.want {
			if _, ok := m[k]; !ok {
				t.Errorf("%s: missing %q in %s", name, k, b)
			}
		}
	}
}

// The duration counts only monitored time inside the month; the report says so
// when that is not the whole spell.
func TestIncidentsClipped(t *testing.T) {
	from, to := month(t, "2026-12")
	now := at("2026-12-23 00:00")
	p := []store.Period{
		period(1, "down", "2026-12-02 00:00", "2026-12-02 01:00"), // whole
		period(2, "down", "2026-11-30 23:00", "2026-12-01 01:00"), // starts before the month
		period(3, "down", "2026-12-10 00:00", "2026-12-10 02:00"), // cut by a gap
		period(4, "down", "2026-12-22 23:00", ""),                 // ongoing, whole so far
		period(5, "down", "2026-11-30 22:00", ""),                 // ongoing since last month
	}
	got := map[string]bool{}
	for _, i := range Incidents(p, [][2]time.Time{gap("2026-12-10 00:30", "2026-12-10 01:00")}, from, to, now, 10) {
		got[i.Hostname] = i.Clipped
	}
	want := map[string]bool{"sw1": false, "sw2": true, "sw3": true, "sw4": false, "sw5": true}
	if !maps.Equal(got, want) {
		t.Fatalf("clipped = %v, want %v", got, want)
	}
	b, _ := json.Marshal(Incident{Clipped: true})
	if !strings.Contains(string(b), `"clipped":true`) {
		t.Fatalf("json = %s", b)
	}
}
