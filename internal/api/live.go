package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"gncnms/internal/store"
)

// Live traffic: the web asks for one port's octet counters every few seconds
// while a person watches the "Langsung" view, and works out bps from the
// difference. Nothing is stored. Any user who can see the device may ask, so
// the reads are bounded per device rather than per staff member:
//   - a port is read from the device at most once per liveMinGap; a request
//     inside the gap gets the last reading (several viewers share one read);
//   - at most liveMaxPorts ports of one device are live at a time; a port no
//     one asked about for liveIdle gives its place back.
const (
	liveMinGap   = time.Second
	liveIdle     = 15 * time.Second
	liveMaxPorts = 4
	liveTimeout  = 2 * time.Second
)

const (
	oidIfHCInOctets  = ".1.3.6.1.2.1.31.1.1.1.6."
	oidIfHCOutOctets = ".1.3.6.1.2.1.31.1.1.1.10."
	oidIfInOctets    = ".1.3.6.1.2.1.2.2.1.10."
	oidIfOutOctets   = ".1.3.6.1.2.1.2.2.1.16."
	oidIfOperStatus  = ".1.3.6.1.2.1.2.2.1.8."
)

// liveReading is one read of a port. Counters are decimal strings because a
// 64-bit counter can pass 2^53, beyond what a JavaScript number holds exactly.
type liveReading struct {
	At        int64  `json:"at"` // Unix milliseconds of the read
	InOctets  string `json:"in_octets"`
	OutOctets string `json:"out_octets"`
	HC        bool   `json:"hc"` // 64-bit counters; false: 32-bit, which wrap
	Oper      int    `json:"oper_status"`
}

type liveKey struct {
	device  int64
	ifIndex int
}

type liveEntry struct {
	mu   sync.Mutex // held during the device read, so one read serves everyone waiting
	read time.Time  // when reading/code were taken; zero before the first read
	data liveReading
	code int // 0 or the HTTP status of a failed read
	msg  string
	seen time.Time // last request; guarded by liveReads.mu
}

type liveReads struct {
	mu      sync.Mutex
	entries map[liveKey]*liveEntry
	now     func() time.Time
}

func newLiveReads() *liveReads {
	return &liveReads{entries: map[liveKey]*liveEntry{}, now: time.Now}
}

// claim returns the entry for k, or nil when the device already has
// liveMaxPorts other live ports. It also forgets idle entries.
func (l *liveReads) claim(k liveKey) *liveEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	busy := 0
	for key, e := range l.entries {
		if now.Sub(e.seen) >= liveIdle {
			delete(l.entries, key)
			continue
		}
		if key.device == k.device && key != k {
			busy++
		}
	}
	e, ok := l.entries[k]
	if !ok {
		if busy >= liveMaxPorts {
			return nil
		}
		e = &liveEntry{}
		l.entries[k] = e
	}
	e.seen = now
	return e
}

func (s *Server) portLive(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	ifIndex, err := strconv.Atoi(chi.URLParam(r, "ifIndex"))
	if err != nil || ifIndex < 1 {
		fail(w, http.StatusBadRequest, "ifIndex tidak valid")
		return
	}
	ps, err := s.Store.Ports.ListByDevice(r.Context(), principal(r).Scope, d.ID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	known := false
	for _, p := range ps {
		known = known || p.IfIndex == ifIndex
	}
	if !known {
		fail(w, http.StatusNotFound, "port tidak ditemukan")
		return
	}
	switch {
	case s.SNMP == nil:
		fail(w, http.StatusServiceUnavailable, "SNMP tidak aktif di server ini")
		return
	case d.Disabled:
		fail(w, http.StatusConflict, "perangkat tidak aktif; aktifkan dulu untuk melihat trafik langsung")
		return
	case d.SNMPCredentialID == nil:
		fail(w, http.StatusConflict, "perangkat tidak punya kredensial SNMP")
		return
	}
	e := s.live.claim(liveKey{device: d.ID, ifIndex: ifIndex})
	if e == nil {
		fail(w, http.StatusTooManyRequests, "sudah ada "+strconv.Itoa(liveMaxPorts)+
			" port perangkat ini yang dipantau langsung; tutup salah satu dulu")
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.read.IsZero() || s.live.now().Sub(e.read) >= liveMinGap {
		e.data, e.code, e.msg = s.readPort(r.Context(), d, ifIndex)
		e.read = s.live.now()
	}
	if e.code != 0 {
		fail(w, e.code, e.msg)
		return
	}
	writeJSON(w, http.StatusOK, e.data)
}

// readPort reads one port's counters with a single GET, asking for both the
// 64-bit and the 32-bit columns so that old agents need no second round trip.
func (s *Server) readPort(ctx context.Context, d store.Device, ifIndex int) (liveReading, int, string) {
	// The read serves every viewer waiting on this port, so it is not tied to
	// the request that happened to start it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), liveTimeout)
	defer cancel()
	c, err := s.SNMP(ctx, d)
	if err != nil {
		return liveReading{}, http.StatusBadGateway, "SNMP gagal: " + err.Error()
	}
	defer c.Close()
	n := strconv.Itoa(ifIndex)
	at := s.live.now()
	v, err := c.Get(ctx, oidIfHCInOctets+n, oidIfHCOutOctets+n, oidIfInOctets+n, oidIfOutOctets+n, oidIfOperStatus+n)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return liveReading{}, http.StatusGatewayTimeout, "perangkat tidak menjawab dalam " + liveTimeout.String()
		}
		return liveReading{}, http.StatusBadGateway, "SNMP gagal: " + err.Error()
	}
	out := liveReading{At: at.UnixMilli()}
	if oper, ok := v[oidIfOperStatus+n].Int(); ok {
		out.Oper = int(oper)
	}
	hcIn, okIn := v[oidIfHCInOctets+n].Uint()
	hcOut, okOut := v[oidIfHCOutOctets+n].Uint()
	if okIn && okOut {
		out.HC = true
		out.InOctets, out.OutOctets = strconv.FormatUint(hcIn, 10), strconv.FormatUint(hcOut, 10)
		return out, 0, ""
	}
	in, okIn := v[oidIfInOctets+n].Uint()
	outO, okOut := v[oidIfOutOctets+n].Uint()
	if !okIn || !okOut {
		// An SNMPv1 agent fails the whole GET over the unknown 64-bit columns:
		// ask again for the 32-bit ones alone.
		v, err = c.Get(ctx, oidIfInOctets+n, oidIfOutOctets+n, oidIfOperStatus+n)
		if err != nil {
			return liveReading{}, http.StatusBadGateway, "SNMP gagal: " + err.Error()
		}
		in, okIn = v[oidIfInOctets+n].Uint()
		outO, okOut = v[oidIfOutOctets+n].Uint()
		if oper, ok := v[oidIfOperStatus+n].Int(); ok {
			out.Oper = int(oper)
		}
	}
	if !okIn || !okOut {
		return liveReading{}, http.StatusBadGateway, "perangkat tidak memberi counter trafik untuk port ini"
	}
	out.InOctets, out.OutOctets = strconv.FormatUint(in, 10), strconv.FormatUint(outO, 10)
	return out, 0, ""
}
