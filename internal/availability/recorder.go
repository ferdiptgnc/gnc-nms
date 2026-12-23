package availability

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"gncnms/internal/status"
	"gncnms/internal/store"
)

const (
	beatEvery  = 30 * time.Second // least time between heartbeat writes
	minMaxGap  = 3 * time.Minute
	purgeEvery = 24 * time.Hour
	keepMonths = 24
)

type periodStore interface {
	Transition(ctx context.Context, tenantID, deviceID int64, hostname, status, reason string, at time.Time) error
	Close(ctx context.Context, deviceID int64, at time.Time) error
	OpenStatus(ctx context.Context, deviceID int64) (string, bool, error)
	Empty(ctx context.Context) (bool, error)
	Backfill(ctx context.Context) (int, error)
	Purge(ctx context.Context, before time.Time) (int64, error)
}

type monitorStore interface {
	Beat(ctx context.Context, now time.Time, maxGap time.Duration) (bool, error)
}

type deviceStore interface {
	ByID(ctx context.Context, id int64) (store.Device, error)
}

// Recorder turns poll results into status periods and monitor heartbeats. It is
// safe for concurrent use.
type Recorder struct {
	periods periodStore
	monitor monitorStore
	devices deviceStore
	maxGap  time.Duration
	loc     *time.Location // where months start
	log     *slog.Logger

	mu     sync.Mutex // guards states
	states map[int64]*deviceState

	beatMu   sync.Mutex // guards lastBeat
	lastBeat time.Time
}

// deviceState serialises the writes of one device.
type deviceState struct {
	mu      sync.Mutex
	written string // status of the open period; "" when not known
}

// NewRecorder builds a recorder. Silences longer than three poll intervals, and
// at least three minutes, count as monitor gaps. loc is where the reports cut
// their months.
func NewRecorder(st *store.Store, pollInterval time.Duration, loc *time.Location, log *slog.Logger) *Recorder {
	if log == nil {
		log = slog.Default()
	}
	return &Recorder{periods: st.Periods, monitor: st.Monitor, devices: st.Devices,
		maxGap: max(minMaxGap, 3*pollInterval), loc: loc, log: log, states: map[int64]*deviceState{}}
}

func (r *Recorder) state(deviceID int64) *deviceState {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.states[deviceID]
	if s == nil {
		s = &deviceState{}
		r.states[deviceID] = s
	}
	return s
}

// Observe records that d held the confirmed status at the given time. It writes
// only when the status differs from the open period; a failed write is retried
// by the next observation.
func (r *Recorder) Observe(ctx context.Context, d store.Device, confirmed, reason string, at time.Time) {
	switch confirmed {
	case status.Up, status.Down, status.Unreachable:
	default:
		return
	}
	if d.Disabled {
		return
	}
	s := r.state(d.ID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.written == confirmed {
		return
	}
	if s.written == "" {
		open, _, err := r.periods.OpenStatus(ctx, d.ID)
		if err != nil {
			r.log.Warn("availability: read open period", "device", d.ID, "err", err)
			return
		}
		if open == confirmed {
			s.written = confirmed
			return
		}
	}
	// The snapshot predates the poll: it still says enabled after a disable, and
	// a new device is named by its first poll.
	cur, err := r.devices.ByID(ctx, d.ID)
	if err != nil {
		r.log.Warn("availability: read device", "device", d.ID, "err", err)
		return
	}
	if cur.Disabled {
		return
	}
	if err := r.periods.Transition(ctx, d.TenantID, d.ID, cur.Hostname, confirmed, reason, at); err != nil {
		r.log.Warn("availability: record period", "device", d.ID, "status", confirmed, "err", err)
		return
	}
	s.written = confirmed
}

// Removed ends the open period of a device that was disabled or is about to be
// deleted.
func (r *Recorder) Removed(ctx context.Context, deviceID int64, at time.Time) {
	s := r.state(deviceID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := r.periods.Close(ctx, deviceID, at); err != nil {
		r.log.Warn("availability: close period", "device", deviceID, "err", err)
		return
	}
	s.written = ""
}

// Beat records that monitoring is alive, at most once per 30 s.
func (r *Recorder) Beat(ctx context.Context, at time.Time) {
	r.beatMu.Lock()
	defer r.beatMu.Unlock()
	if !r.lastBeat.IsZero() && at.Sub(r.lastBeat) < beatEvery {
		return
	}
	gap, err := r.monitor.Beat(ctx, at, r.maxGap)
	if err != nil {
		r.log.Warn("availability: heartbeat", "err", err)
		return
	}
	r.lastBeat = at
	if gap {
		r.log.Info("availability: monitoring gap recorded", "until", at)
	}
}

// Start backfills an empty periods table from the event log before returning,
// so call it before polling starts. It then purges old history daily until ctx
// ends.
func (r *Recorder) Start(ctx context.Context) {
	r.backfill(ctx)
	go func() {
		t := time.NewTicker(purgeEvery)
		defer t.Stop()
		for {
			if _, err := r.periods.Purge(ctx, purgeCutoff(time.Now(), r.loc)); err != nil {
				r.log.Warn("availability: purge", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// purgeCutoff is the start of the oldest month that the reports serve: the one
// keepMonths before the current month. A period that ends after it is kept, so
// that month is never partly purged.
func purgeCutoff(now time.Time, loc *time.Location) time.Time {
	y, m, _ := now.In(loc).Date()
	return time.Date(y, m-keepMonths, 1, 0, 0, 0, 0, loc)
}

func (r *Recorder) backfill(ctx context.Context) {
	empty, err := r.periods.Empty(ctx)
	if err != nil {
		r.log.Warn("availability: backfill", "err", err)
		return
	}
	if !empty {
		return
	}
	n, err := r.periods.Backfill(ctx)
	if err != nil {
		r.log.Warn("availability: backfill", "err", err)
		return
	}
	if n > 0 {
		r.log.Info("availability: periods built from events", "periods", n)
	}
}
