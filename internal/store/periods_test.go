package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gncnms/internal/store"
)

var pt0 = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

func periodDevice(t *testing.T, s *store.Store, tenantID int64, hostname, ip string) store.Device {
	t.Helper()
	d, err := s.Devices.Create(context.Background(), store.Scope{All: true},
		store.Device{TenantID: tenantID, Hostname: hostname, IP: ip}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func transition(t *testing.T, s *store.Store, d store.Device, status string, at time.Time) {
	t.Helper()
	if err := s.Periods.Transition(context.Background(), d.TenantID, d.ID, d.Hostname, status, "why "+status, at); err != nil {
		t.Fatal(err)
	}
}

func periods(t *testing.T, s *store.Store, from, to time.Time, tenantIDs ...int64) []store.Period {
	t.Helper()
	out, err := s.Periods.Range(context.Background(), tenantIDs, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wantPeriod(t *testing.T, p store.Period, status string, start time.Time, end *time.Time) {
	t.Helper()
	endOK := (p.EndedAt == nil) == (end == nil) && (end == nil || p.EndedAt.Equal(*end))
	if p.Status != status || !p.StartedAt.Equal(start) || !endOK {
		t.Fatalf("period = %s [%v, %v), want %s [%v, %v)", p.Status, p.StartedAt, p.EndedAt, status, start, end)
	}
}

func TestTransitionClosesAndOpens(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "core-a", "10.0.0.1")
	t1, t2, t3 := pt0.Add(time.Hour), pt0.Add(2*time.Hour), pt0.Add(3*time.Hour)

	if ok, err := s.Periods.Empty(ctx); err != nil || !ok {
		t.Fatalf("Empty on a new table = %v %v", ok, err)
	}
	if st, ok, err := s.Periods.OpenStatus(ctx, d.ID); err != nil || ok || st != "" {
		t.Fatalf("OpenStatus before any period = %q %v %v", st, ok, err)
	}
	transition(t, s, d, "up", pt0)
	transition(t, s, d, "down", t1)
	transition(t, s, d, "down", t2)

	got := periods(t, s, pt0, t3, a.ID)
	if len(got) != 2 {
		t.Fatalf("periods = %+v, want 2", got)
	}
	wantPeriod(t, got[0], "up", pt0, &t1)
	wantPeriod(t, got[1], "down", t1, nil)
	p := got[1]
	if p.TenantID != a.ID || p.DeviceID == nil || *p.DeviceID != d.ID || p.Hostname != "core-a" || p.Reason != "why down" {
		t.Fatalf("columns: %+v", p)
	}
	if st, ok, err := s.Periods.OpenStatus(ctx, d.ID); err != nil || !ok || st != "down" {
		t.Fatalf("OpenStatus = %q %v %v", st, ok, err)
	}
	if ok, err := s.Periods.Empty(ctx); err != nil || ok {
		t.Fatalf("Empty with rows = %v %v", ok, err)
	}
	// overlap is half-open and filtered by tenant
	if got := periods(t, s, t1, t2, a.ID); len(got) != 1 || got[0].Status != "down" {
		t.Fatalf("range from the boundary = %+v", got)
	}
	if got := periods(t, s, pt0, t1, a.ID); len(got) != 1 || got[0].Status != "up" {
		t.Fatalf("range up to the boundary = %+v", got)
	}
	if got := periods(t, s, pt0, t3, b.ID); len(got) != 0 {
		t.Fatalf("other tenant sees %+v", got)
	}
	if got := periods(t, s, pt0, t3); len(got) != 0 {
		t.Fatalf("no tenants sees %+v", got)
	}

	if err := s.Periods.Close(ctx, d.ID, t2); err != nil {
		t.Fatal(err)
	}
	if err := s.Periods.Close(ctx, d.ID, t3); err != nil {
		t.Fatalf("close with nothing open: %v", err)
	}
	wantPeriod(t, periods(t, s, pt0, t3, a.ID)[1], "down", t1, &t2)
	if _, ok, err := s.Periods.OpenStatus(ctx, d.ID); err != nil || ok {
		t.Fatalf("OpenStatus after close = %v %v", ok, err)
	}
}

// A manual poll can overlap the scheduled one for the same device.
func TestTransitionConcurrent(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "core-a", "10.0.0.1")
	errs := make(chan error)
	for i := range 8 {
		go func() {
			errs <- s.Periods.Transition(ctx, a.ID, d.ID, d.Hostname, []string{"up", "down"}[i%2], "", pt0)
		}()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

func TestDeleteKeepsHistory(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "core-a", "10.0.0.1")
	t1 := pt0.Add(time.Hour)
	transition(t, s, d, "up", pt0)
	transition(t, s, d, "down", t1)
	if err := s.Devices.Delete(ctx, store.Scope{All: true}, d.ID); err != nil {
		t.Fatal(err)
	}
	got := periods(t, s, pt0, t1.Add(time.Hour), a.ID)
	if len(got) != 2 {
		t.Fatalf("periods after delete = %+v", got)
	}
	for _, p := range got {
		if p.DeviceID != nil || p.Hostname != "core-a" {
			t.Fatalf("after delete: %+v", p)
		}
	}
	// deleting the customer removes the history
	if err := s.Tenants.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Periods.Empty(ctx); err != nil || !ok {
		t.Fatalf("history left after tenant delete: %v %v", ok, err)
	}
}

func TestBackfillFromEvents(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	da := periodDevice(t, s, a.ID, "core-a", "10.0.0.1")
	db := periodDevice(t, s, b.ID, "core-b", "10.0.0.2")
	t1, t2 := pt0.Add(time.Hour), pt0.Add(2*time.Hour)
	event := func(d store.Device, kind string, at time.Time) {
		t.Helper()
		if _, err := s.Pool().Exec(ctx, "INSERT INTO events(tenant_id, device_id, kind, message, created_at) VALUES($1,$2,$3,'m',$4)",
			d.TenantID, d.ID, kind, at); err != nil {
			t.Fatal(err)
		}
	}
	// inserted out of order: time decides, not id
	event(da, "became_up", t2)
	event(da, "became_up", pt0)
	event(da, "became_down", t1)
	event(da, "became_warning", t1.Add(time.Minute))
	event(da, "rebooted", t2.Add(time.Minute))
	event(db, "unreachable", t1)

	n, err := s.Periods.Backfill(ctx)
	if err != nil || n != 4 {
		t.Fatalf("Backfill = %d %v, want 4", n, err)
	}
	got := periods(t, s, pt0, t2.Add(time.Hour), a.ID)
	if len(got) != 3 {
		t.Fatalf("periods = %+v, want 3", got)
	}
	wantPeriod(t, got[0], "up", pt0, &t1)
	wantPeriod(t, got[1], "down", t1, &t2)
	wantPeriod(t, got[2], "up", t2, nil)
	if got[0].Hostname != "core-a" || got[0].DeviceID == nil || *got[0].DeviceID != da.ID {
		t.Fatalf("columns: %+v", got[0])
	}
	other := periods(t, s, pt0, t2.Add(time.Hour), b.ID)
	if len(other) != 1 || other[0].Hostname != "core-b" {
		t.Fatalf("other device = %+v", other)
	}
	wantPeriod(t, other[0], "unreachable", t1, nil)
}

func TestBeatRecordsGap(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	t1, t10 := pt0.Add(time.Minute), pt0.Add(11*time.Minute)
	for _, c := range []struct {
		at   time.Time
		want bool
	}{{pt0, false}, {t1, false}, {t10, true}, {t10.Add(3 * time.Minute), false}} {
		gap, err := s.Monitor.Beat(ctx, c.at, 3*time.Minute)
		if err != nil || gap != c.want {
			t.Fatalf("Beat(%v) = %v %v, want %v", c.at, gap, err, c.want)
		}
	}
	gaps, err := s.Monitor.Gaps(ctx, pt0, t10.Add(time.Hour))
	if err != nil || len(gaps) != 1 || !gaps[0][0].Equal(t1) || !gaps[0][1].Equal(t10) {
		t.Fatalf("gaps = %v %v, want [%v, %v)", gaps, err, t1, t10)
	}
	// half-open overlap
	for _, r := range [][2]time.Time{{pt0, t1}, {t10, t10.Add(time.Hour)}} {
		if gaps, err := s.Monitor.Gaps(ctx, r[0], r[1]); err != nil || len(gaps) != 0 {
			t.Fatalf("gaps outside %v = %v %v", r, gaps, err)
		}
	}
}

func TestPurge24Months(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "core-a", "10.0.0.1")
	now := pt0
	cutoff := now.AddDate(0, -24, 0)
	old := cutoff.AddDate(0, -1, 0)
	transition(t, s, d, "up", old)
	transition(t, s, d, "down", old.Add(time.Hour))                // closes the old "up"
	transition(t, s, d, "up", cutoff.Add(time.Hour))               // "down" ends after the cutoff
	for _, at := range []time.Time{old, old.Add(time.Hour), now} { // one old gap, one recent
		if _, err := s.Monitor.Beat(ctx, at, 3*time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.Periods.Purge(ctx, cutoff)
	if err != nil || n != 2 {
		t.Fatalf("Purge = %d %v, want 2 (one period, one gap)", n, err)
	}
	got := periods(t, s, old, now, a.ID)
	if len(got) != 2 || got[0].Status != "down" || got[1].Status != "up" {
		t.Fatalf("kept periods = %+v", got)
	}
	if gaps, err := s.Monitor.Gaps(ctx, old, now); err != nil || len(gaps) != 1 {
		t.Fatalf("kept gaps = %v %v", gaps, err)
	}
}

func TestTenantSLATargetBounds(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	if a.SLATarget != 99.5 {
		t.Fatalf("default target = %v, want 99.5", a.SLATarget)
	}
	for _, bad := range []float64{89.9, 100.1, 1000} {
		if _, err := s.Tenants.Create(ctx, store.Tenant{Name: "X", Slug: "x", SLATarget: bad}); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("create %v: err=%v, want ErrInvalid", bad, err)
		}
		in := a
		in.SLATarget = bad
		if _, err := s.Tenants.Update(ctx, in); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("update %v: err=%v, want ErrInvalid", bad, err)
		}
	}
	c, err := s.Tenants.Create(ctx, store.Tenant{Name: "C", Slug: "c", SLATarget: 90})
	if err != nil || c.SLATarget != 90 {
		t.Fatalf("create at 90: %+v %v", c, err)
	}
	c.SLATarget = 99.999
	if c, err = s.Tenants.Update(ctx, c); err != nil || c.SLATarget != 99.999 {
		t.Fatalf("update: %+v %v", c, err)
	}
	if got, err := s.Tenants.Get(ctx, only(c.ID), c.ID); err != nil || got.SLATarget != 99.999 {
		t.Fatalf("get: %+v %v", got, err)
	}
}

// A backward clock step or an out-of-order poll result must not leave inverted
// or overlapping periods.
func TestTransitionAndCloseEarlierThanStart(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "core-a", "10.0.0.1")
	t1, t2 := pt0.Add(time.Hour), pt0.Add(2*time.Hour)
	all := func() []store.Period { return periods(t, s, pt0.Add(-time.Hour), t2.Add(time.Hour), a.ID) }

	transition(t, s, d, "up", t1)
	transition(t, s, d, "down", pt0)
	got := all()
	if len(got) != 2 {
		t.Fatalf("periods = %+v, want 2", got)
	}
	wantPeriod(t, got[0], "up", t1, &t1)
	wantPeriod(t, got[1], "down", t1, nil)

	if err := s.Periods.Close(ctx, d.ID, pt0); err != nil {
		t.Fatal(err)
	}
	got = all()
	if len(got) != 2 {
		t.Fatalf("periods after close = %+v, want 2", got)
	}
	wantPeriod(t, got[1], "down", t1, &t1)
}

// Disabled devices are never polled again, so their history must not stay open.
func TestBackfillClosesDisabledDevices(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	t1, t2 := pt0.Add(time.Hour), pt0.Add(2*time.Hour)
	disabled := func(hostname, ip string, lastPolled *time.Time) store.Device {
		t.Helper()
		d := periodDevice(t, s, a.ID, hostname, ip)
		if _, err := s.Pool().Exec(ctx, "UPDATE devices SET disabled=true, last_polled_at=$2 WHERE id=$1", d.ID, lastPolled); err != nil {
			t.Fatal(err)
		}
		for _, e := range []struct {
			kind string
			at   time.Time
		}{{"became_up", pt0}, {"became_down", t1}} {
			if _, err := s.Pool().Exec(ctx, "INSERT INTO events(tenant_id, device_id, kind, message, created_at) VALUES($1,$2,$3,'m',$4)",
				a.ID, d.ID, e.kind, e.at); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	early := pt0.Add(30 * time.Minute)
	for _, c := range []struct {
		device  store.Device
		lastEnd time.Time
	}{
		{disabled("polled", "10.0.0.1", &t2), t2},
		{disabled("never-polled", "10.0.0.2", nil), t1},
		{disabled("polled-before-event", "10.0.0.3", &early), t1},
	} {
		if ok, err := s.Periods.Empty(ctx); err != nil {
			t.Fatal(err)
		} else if ok {
			if n, err := s.Periods.Backfill(ctx); err != nil || n != 6 {
				t.Fatalf("Backfill = %d %v, want 6", n, err)
			}
		}
		var got []store.Period
		for _, p := range periods(t, s, pt0, t2.Add(time.Hour), a.ID) {
			if p.Hostname == c.device.Hostname {
				got = append(got, p)
			}
		}
		if len(got) != 2 {
			t.Fatalf("%s: periods = %+v, want 2", c.device.Hostname, got)
		}
		wantPeriod(t, got[0], "up", pt0, &t1)
		wantPeriod(t, got[1], "down", t1, &c.lastEnd)
	}
}

// With no open period, a late result must still not reach into closed history.
func TestTransitionAfterCloseDoesNotOverlap(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "core-a", "10.0.0.1")
	t1, t2 := pt0.Add(time.Hour), pt0.Add(2*time.Hour)

	transition(t, s, d, "up", pt0)
	if err := s.Periods.Close(ctx, d.ID, t2); err != nil {
		t.Fatal(err)
	}
	transition(t, s, d, "down", t1)

	got := periods(t, s, pt0, t2.Add(time.Hour), a.ID)
	if len(got) != 2 {
		t.Fatalf("periods = %+v, want 2", got)
	}
	wantPeriod(t, got[0], "up", pt0, &t2)
	wantPeriod(t, got[1], "down", t2, nil)
}

func TestDeleteDeviceClosesOpenPeriod(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "core-a", "10.0.0.1")
	transition(t, s, d, "down", pt0)

	// Another tenant can neither delete the device nor end its period.
	if err := s.Devices.Delete(ctx, store.Scope{TenantIDs: []int64{b.ID}}, d.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-tenant delete = %v, want ErrNotFound", err)
	}
	if _, open, err := s.Periods.OpenStatus(ctx, d.ID); err != nil || !open {
		t.Fatalf("period after refused delete: open=%v err=%v", open, err)
	}

	if err := s.Devices.Delete(ctx, store.Scope{TenantIDs: []int64{a.ID}}, d.ID); err != nil {
		t.Fatal(err)
	}
	got := periods(t, s, pt0, time.Now().Add(time.Hour), a.ID)
	if len(got) != 1 || got[0].Hostname != "core-a" || got[0].DeviceID != nil || got[0].EndedAt == nil {
		t.Fatalf("history after delete = %+v, want one closed period", got)
	}
}

func rename(t *testing.T, s *store.Store, d store.Device, hostname string) {
	t.Helper()
	d.Hostname = hostname
	if _, err := s.Devices.Update(context.Background(), store.Scope{All: true}, d, store.WriteOpts{}); err != nil {
		t.Fatal(err)
	}
}

func TestRangeReturnsCurrentHostname(t *testing.T) {
	s := newStore(t)
	a, _ := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "10.0.0.1", "10.0.0.1")
	transition(t, s, d, "up", pt0)
	rename(t, s, d, "core-a")
	got := periods(t, s, pt0, pt0.Add(time.Hour), a.ID)
	if len(got) != 1 || got[0].Hostname != "core-a" {
		t.Fatalf("periods after rename = %+v, want hostname core-a", got)
	}
}

func TestDeleteKeepsFinalHostname(t *testing.T) {
	s := newStore(t)
	a, _ := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "10.0.0.1", "10.0.0.1")
	other := periodDevice(t, s, a.ID, "ap-1", "10.0.0.2")
	transition(t, s, d, "up", pt0)
	transition(t, s, d, "down", pt0.Add(time.Hour))
	transition(t, s, other, "up", pt0)
	rename(t, s, d, "core-a")
	if err := s.Devices.Delete(context.Background(), store.Scope{All: true}, d.ID); err != nil {
		t.Fatal(err)
	}
	var deleted, kept int
	for _, p := range periods(t, s, pt0, pt0.Add(2*time.Hour), a.ID) {
		switch {
		case p.DeviceID == nil && p.Hostname == "core-a":
			deleted++
		case p.DeviceID != nil && p.Hostname == "ap-1":
			kept++
		default:
			t.Fatalf("after delete: %+v", p)
		}
	}
	if deleted != 2 || kept != 1 {
		t.Fatalf("deleted = %d, other = %d; want 2 and 1", deleted, kept)
	}
}

// The period queries by device and by overlap must not scan the whole table.
func TestPeriodIndexes(t *testing.T) {
	s := newStore(t)
	for name, want := range map[string]string{
		"dsp_device_time": "(device_id, started_at)",
		"dsp_tenant_end":  "(tenant_id, COALESCE(ended_at, 'infinity'::timestamp with time zone))",
	} {
		var def string
		err := s.Pool().QueryRow(context.Background(),
			"SELECT indexdef FROM pg_indexes WHERE schemaname=current_schema() AND indexname=$1", name).Scan(&def)
		if err != nil || !strings.Contains(def, want) {
			t.Errorf("index %s = %q %v, want it on %s", name, def, err, want)
		}
	}
}

// No event is logged while a device flaps, so that spell is not monitored.
func TestBackfillExcludesFlapping(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	d := periodDevice(t, s, a.ID, "core-a", "10.0.0.1")
	t1, t2 := pt0.Add(time.Hour), pt0.Add(2*time.Hour)
	for _, e := range []struct {
		kind string
		at   time.Time
	}{{"became_up", pt0}, {"flapping_start", t1}, {"flapping_end", t2}, {"became_down", t2}} {
		if _, err := s.Pool().Exec(ctx, "INSERT INTO events(tenant_id, device_id, kind, message, created_at) VALUES($1,$2,$3,'m',$4)",
			a.ID, d.ID, e.kind, e.at); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.Periods.Backfill(ctx); err != nil || n != 2 {
		t.Fatalf("Backfill = %d %v, want 2", n, err)
	}
	got := periods(t, s, pt0, t2.Add(time.Hour), a.ID)
	if len(got) != 2 {
		t.Fatalf("periods = %+v, want 2", got)
	}
	wantPeriod(t, got[0], "up", pt0, &t1)
	wantPeriod(t, got[1], "down", t2, nil)
	if spell := periods(t, s, t1, t2, a.ID); len(spell) != 0 {
		t.Fatalf("flapping spell is covered by %+v", spell)
	}
}
