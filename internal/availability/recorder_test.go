package availability

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

// fakePeriods keeps the open status per device and counts the writes.
type fakePeriods struct {
	open                          map[int64]string
	transitions, closes, backfill int
	hostname                      string // of the last transition
	err                           error
	empty                         bool
	purged                        chan time.Time
}

func (f *fakePeriods) Transition(_ context.Context, _, deviceID int64, hostname, status, _ string, _ time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.transitions++
	f.hostname = hostname
	f.open[deviceID] = status
	return nil
}

func (f *fakePeriods) Close(_ context.Context, deviceID int64, _ time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.closes++
	delete(f.open, deviceID)
	return nil
}

func (f *fakePeriods) OpenStatus(_ context.Context, deviceID int64) (string, bool, error) {
	s, ok := f.open[deviceID]
	return s, ok, nil
}

func (f *fakePeriods) Empty(context.Context) (bool, error)   { return f.empty, nil }
func (f *fakePeriods) Backfill(context.Context) (int, error) { f.backfill++; return 0, nil }

func (f *fakePeriods) Purge(_ context.Context, before time.Time) (int64, error) {
	f.purged <- before
	return 0, nil
}

type fakeMonitor struct {
	beats []time.Time
	err   error
}

func (f *fakeMonitor) Beat(_ context.Context, now time.Time, _ time.Duration) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	f.beats = append(f.beats, now)
	return false, nil
}

// fakeDevices answers with a stored, enabled device unless told otherwise.
type fakeDevices map[int64]store.Device

func (f fakeDevices) ByID(_ context.Context, id int64) (store.Device, error) {
	return f[id], nil
}

var (
	rt0  = time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	rdev = store.Device{ID: 7, TenantID: 1, Hostname: "core"}
)

func testRecorder(interval time.Duration) (*Recorder, *fakePeriods, *fakeMonitor, fakeDevices) {
	p := &fakePeriods{open: map[int64]string{}, purged: make(chan time.Time, 1)}
	m, d := &fakeMonitor{}, fakeDevices{}
	r := NewRecorder(&store.Store{}, interval, wib, slog.New(slog.DiscardHandler))
	r.periods, r.monitor, r.devices = p, m, d
	return r, p, m, d
}

func observe(r *Recorder, d store.Device, statuses ...string) {
	for i, s := range statuses {
		r.Observe(context.Background(), d, s, "", rt0.Add(time.Duration(i)*time.Minute))
	}
}

func TestObserveWritesOnlyOnChange(t *testing.T) {
	r, p, _, _ := testRecorder(time.Minute)
	observe(r, rdev, "up", "up", "up", "down")
	if p.transitions != 2 || p.open[rdev.ID] != "down" {
		t.Fatalf("transitions = %d, open = %q; want 2, down", p.transitions, p.open[rdev.ID])
	}
}

func TestObserveAfterRestartReadsOpen(t *testing.T) {
	r, p, _, _ := testRecorder(time.Minute)
	p.open[rdev.ID] = "down"
	observe(r, rdev, "down", "down")
	if p.transitions != 0 {
		t.Fatalf("transitions = %d, want 0", p.transitions)
	}
}

// A new device's first poll names it, after the snapshot the poll started from.
func TestObserveWritesCurrentHostname(t *testing.T) {
	r, p, _, stored := testRecorder(time.Minute)
	stored[rdev.ID] = rdev
	before := rdev
	before.Hostname = "10.1.0.1"
	observe(r, before, "up")
	if p.hostname != rdev.Hostname {
		t.Fatalf("hostname written = %q, want %q", p.hostname, rdev.Hostname)
	}
}

func TestObserveIgnoresUnknown(t *testing.T) {
	r, p, _, _ := testRecorder(time.Minute)
	observe(r, rdev, "", "unknown", "warning")
	if p.transitions != 0 {
		t.Fatalf("transitions = %d, want 0", p.transitions)
	}
}

func TestObserveIgnoresDisabled(t *testing.T) {
	r, p, _, stored := testRecorder(time.Minute)
	off := rdev
	off.Disabled = true
	observe(r, off, "down")
	// A snapshot taken before the disable still says enabled.
	stored[rdev.ID] = off
	observe(r, rdev, "down")
	if p.transitions != 0 {
		t.Fatalf("transitions = %d, want 0", p.transitions)
	}
}

func TestRemovedForgetsStatus(t *testing.T) {
	r, p, _, _ := testRecorder(time.Minute)
	observe(r, rdev, "up")
	r.Removed(context.Background(), rdev.ID, rt0.Add(time.Hour))
	if p.closes != 1 {
		t.Fatalf("closes = %d, want 1", p.closes)
	}
	observe(r, rdev, "up")
	if p.transitions != 2 || p.open[rdev.ID] != "up" {
		t.Fatalf("transitions = %d, open = %q; want a new up period", p.transitions, p.open[rdev.ID])
	}
}

func TestObserveRetriesFailedWrite(t *testing.T) {
	r, p, _, _ := testRecorder(time.Minute)
	observe(r, rdev, "up")
	p.err = errors.New("db away")
	observe(r, rdev, "down")
	p.err = nil
	observe(r, rdev, "down")
	if p.transitions != 2 || p.open[rdev.ID] != "down" {
		t.Fatalf("transitions = %d, open = %q; want 2, down", p.transitions, p.open[rdev.ID])
	}
}

func TestBeatThrottled(t *testing.T) {
	r, _, m, _ := testRecorder(time.Minute)
	for _, after := range []time.Duration{0, 10 * time.Second, 40 * time.Second} {
		r.Beat(context.Background(), rt0.Add(after))
	}
	if len(m.beats) != 2 {
		t.Fatalf("beats = %v, want 2", m.beats)
	}
}

func TestBeatRetriesFailedWrite(t *testing.T) {
	r, _, m, _ := testRecorder(time.Minute)
	m.err = errors.New("db away")
	r.Beat(context.Background(), rt0)
	m.err = nil
	r.Beat(context.Background(), rt0.Add(time.Second))
	if len(m.beats) != 1 {
		t.Fatalf("beats = %v, want the retry", m.beats)
	}
}

func TestMaxGapFollowsPollInterval(t *testing.T) {
	for interval, want := range map[time.Duration]time.Duration{5 * time.Minute: 15 * time.Minute, time.Minute: 3 * time.Minute, 10 * time.Second: 3 * time.Minute} {
		r, _, _, _ := testRecorder(interval)
		if r.maxGap != want {
			t.Errorf("maxGap(%v) = %v, want %v", interval, r.maxGap, want)
		}
	}
}

func TestStartBackfillsEmptyTableThenPurges(t *testing.T) {
	for _, empty := range []bool{true, false} {
		r, p, _, _ := testRecorder(time.Minute)
		p.empty = empty
		ctx, cancel := context.WithCancel(context.Background())
		before := purgeCutoff(time.Now(), wib)
		r.Start(ctx)
		// Backfill is done by the time Start returns.
		if want := map[bool]int{true: 1}[empty]; p.backfill != want {
			t.Fatalf("empty=%v: backfill = %d, want %d", empty, p.backfill, want)
		}
		if cut := <-p.purged; cut.Before(before) || cut.After(purgeCutoff(time.Now(), wib)) {
			t.Fatalf("purge cutoff = %v, want %v", cut, before)
		}
		cancel()
	}
}

// The API serves the current month and 24 before it, so none of those is purged
// even in part.
func TestPurgeCutoffIsStartOfOldestMonth(t *testing.T) {
	for now, want := range map[string]string{
		"2026-12-23 19:00": "2024-12-01 00:00",
		"2026-01-01 00:00": "2024-01-01 00:00",
		"2026-03-31 23:59": "2024-03-01 00:00",
	} {
		// The month is the local one, whatever zone the clock reports.
		if got := purgeCutoff(at(now), wib); !got.Equal(at(want)) {
			t.Errorf("purgeCutoff(%s) = %v, want %s", now, got, want)
		}
	}
}

// signalPurge reports when a real store has purged.
type signalPurge struct {
	periodStore
	done chan struct{}
}

func (s signalPurge) Purge(ctx context.Context, before time.Time) (int64, error) {
	n, err := s.periodStore.Purge(ctx, before)
	s.done <- struct{}{}
	return n, err
}

func TestPurgeKeepsOldestReportedMonth(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st := store.New(testutil.NewDB(t), nil)
	tenant, err := st.Tenants.Create(ctx, store.Tenant{Name: "A", Slug: "a", SLATarget: 99.5})
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.Devices.Create(ctx, store.Scope{All: true}, store.Device{TenantID: tenant.ID, Hostname: "core", IP: "10.0.0.1"}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	y, m, _ := time.Now().In(wib).Date()
	oldest := time.Date(y, m-24, 1, 0, 0, 0, 0, wib)
	if err := st.Periods.Transition(ctx, tenant.ID, d.ID, d.Hostname, "down", "", oldest.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.Periods.Close(ctx, d.ID, oldest.AddDate(0, 0, 1).Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	r := NewRecorder(st, time.Minute, wib, slog.New(slog.DiscardHandler))
	purged := signalPurge{st.Periods, make(chan struct{}, 1)}
	r.periods = purged
	r.Start(ctx)
	<-purged.done

	got, err := st.Periods.Range(ctx, []int64{tenant.ID}, oldest, oldest.AddDate(0, 1, 0))
	if err != nil || len(got) != 1 {
		t.Fatalf("periods of the oldest month = %+v %v, want the one ending on day 2", got, err)
	}
}
