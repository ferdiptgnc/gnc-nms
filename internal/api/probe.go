package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"gncnms/internal/custompoll"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// Probes (SNMP walk and poller Uji) hit customer devices on demand, so they
// are staff only, one at a time per device and at most probeRate per user
// per minute (spec 8.1, 8.2).
const (
	probeRate        = 10
	probeWindow      = time.Minute
	probeTimeout     = 30 * time.Second
	walkDefaultRows  = 1000
	walkMaxRows      = custompoll.MaxRowsLimit
	pollerTestMaxRow = 20
)

type probeLimiter struct {
	mu   sync.Mutex
	busy map[int64]bool
	hits map[int64][]time.Time
	now  func() time.Time
}

func newProbeLimiter() *probeLimiter {
	return &probeLimiter{busy: map[int64]bool{}, hits: map[int64][]time.Time{}, now: time.Now}
}

// acquire claims the device for userID. It answers 0 and a release func, or
// 409 when the device is already probed, or 429 when the user hit the rate.
// Only started probes count toward the rate.
func (l *probeLimiter) acquire(deviceID, userID int64) (int, func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	recent := l.hits[userID][:0]
	for _, t := range l.hits[userID] {
		if now.Sub(t) < probeWindow {
			recent = append(recent, t)
		}
	}
	l.hits[userID] = recent
	if l.busy[deviceID] {
		return http.StatusConflict, nil
	}
	if len(recent) >= probeRate {
		return http.StatusTooManyRequests, nil
	}
	l.busy[deviceID] = true
	l.hits[userID] = append(recent, now)
	return 0, func() {
		l.mu.Lock()
		delete(l.busy, deviceID)
		l.mu.Unlock()
	}
}

// startProbe applies the limiter; on refusal it answers and returns nil.
func (s *Server) startProbe(w http.ResponseWriter, r *http.Request, deviceID int64) func() {
	if s.SNMP == nil {
		fail(w, http.StatusServiceUnavailable, "SNMP tidak aktif di server ini")
		return nil
	}
	code, release := s.probes.acquire(deviceID, principal(r).User.ID)
	switch code {
	case http.StatusConflict:
		fail(w, code, "perangkat ini sedang di-walk atau diuji; tunggu sampai selesai")
	case http.StatusTooManyRequests:
		fail(w, code, fmt.Sprintf("batas %d walk atau uji per menit tercapai; coba lagi sebentar lagi", probeRate))
	}
	return release
}

// probeDevice loads a device in the caller's scope for a staff probe.
func (s *Server) probeDevice(w http.ResponseWriter, r *http.Request, id int64) (store.Device, bool) {
	if !isStaff(principal(r)) {
		forbidden(w)
		return store.Device{}, false
	}
	d, err := s.Store.Devices.Get(r.Context(), principal(r).Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return store.Device{}, false
	}
	return d, true
}

type walkRow struct {
	OID   string `json:"oid"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

func (s *Server) snmpWalk(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	d, ok := s.probeDevice(w, r, id)
	if !ok {
		return
	}
	var in struct {
		OID     string `json:"oid"`
		MaxRows int    `json:"max_rows"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.MaxRows == 0 {
		in.MaxRows = walkDefaultRows
	}
	if in.MaxRows < 1 || in.MaxRows > walkMaxRows {
		fail(w, http.StatusBadRequest, fmt.Sprintf("max_rows 1 sampai %d", walkMaxRows))
		return
	}
	idx := s.mibIndex()
	root, ok := idx.OID(in.OID)
	if !ok {
		fail(w, http.StatusBadRequest, "OID atau nama MIB tidak dikenal")
		return
	}
	release := s.startProbe(w, r, d.ID)
	if release == nil {
		return
	}
	defer release()
	// Staff-only entry (no tenant): customers never see OIDs or MIB names.
	s.audit(r, 0, "snmp.walk", fmt.Sprintf("device:%d %s %s", d.ID, d.Hostname, root))
	ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
	defer cancel()
	start := time.Now()
	c, err := s.SNMP(ctx, d)
	if err != nil {
		fail(w, http.StatusBadGateway, "SNMP gagal: "+err.Error())
		return
	}
	defer c.Close()
	pdus, truncated, err := c.WalkLimit(ctx, root, in.MaxRows)
	if err != nil {
		fail(w, http.StatusBadGateway, "walk gagal: "+err.Error())
		return
	}
	rows := make([]walkRow, 0, len(pdus))
	for _, p := range pdus {
		name, _ := idx.Name(p.OID)
		typ, text := walkValue(p.Value)
		rows = append(rows, walkRow{OID: p.OID, Name: name, Type: typ, Value: text})
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "truncated": truncated,
		"duration_ms": time.Since(start).Milliseconds()})
}

// pollerTest runs an unsaved definition once on one device ("Uji di
// perangkat") and returns at most 20 rows plus a note per field that never
// produced a value.
func (s *Server) pollerTest(w http.ResponseWriter, r *http.Request) {
	if !isStaff(principal(r)) {
		forbidden(w)
		return
	}
	var in struct {
		Kind       string                 `json:"kind"`
		Definition store.PollerDefinition `json:"definition"`
		DeviceID   int64                  `json:"device_id"`
	}
	if !decode(w, r, &in) {
		return
	}
	d, ok := s.probeDevice(w, r, in.DeviceID)
	if !ok {
		return
	}
	p := store.Poller{Key: "uji", Name: "Uji", Kind: in.Kind, Definition: in.Definition}
	custompoll.Defaults(&p)
	if errs := custompoll.Validate(p); errs != nil {
		invalidPoller(w, errs)
		return
	}
	if p.Kind == "table" {
		p.Definition.MaxRows = min(p.Definition.MaxRows, pollerTestMaxRow)
	}
	release := s.startProbe(w, r, d.ID)
	if release == nil {
		return
	}
	defer release()
	target := p.Definition.Table
	if target == "" && len(p.Definition.Fields) > 0 {
		target = p.Definition.Fields[0].OID
	}
	s.audit(r, 0, "poller.test", fmt.Sprintf("device:%d %s %s", d.ID, d.Hostname, target))
	ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
	defer cancel()
	c, err := s.SNMP(ctx, d)
	if err != nil {
		fail(w, http.StatusBadGateway, "SNMP gagal: "+err.Error())
		return
	}
	defer c.Close()
	res := custompoll.RunBatch(ctx, c, []store.Poller{p})[0]
	if res.Err != nil {
		fail(w, http.StatusBadGateway, "uji gagal: "+res.Err.Error())
		return
	}
	rows := make([]store.PollerRow, 0, len(res.Rows))
	for _, row := range res.Rows {
		rows = append(rows, store.PollerRow{Index: row.Index, Values: row.Values})
	}
	errs := map[string]string{}
	for _, f := range p.Definition.Fields {
		seen := false
		for _, row := range res.Rows {
			if row.Values[f.Name] != nil {
				seen = true
				break
			}
		}
		switch {
		case seen:
		case f.Formula != "":
			errs[f.Name] = "rumus tidak menghasilkan nilai (input kosong atau pembagian nol)"
		default:
			errs[f.Name] = "tidak ada nilai di OID ini pada perangkat"
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "truncated": res.Truncated, "errors": errs,
		"duration_ms": res.Duration.Milliseconds()})
}

// walkValue renders a walked value. An OCTET STRING that is not text (a MAC
// address, a bitmap) is shown as hex bytes with type "hex"; trailing NULs
// some agents append to text do not make it binary.
func walkValue(v snmpx.Value) (typ, text string) {
	if v.Type() != "octets" || printable(bytes.TrimRight(v.Raw(), "\x00")) {
		return v.Type(), v.String()
	}
	raw := v.Raw()
	parts := make([]string, len(raw))
	for i, c := range raw {
		parts[i] = fmt.Sprintf("%02X", c)
	}
	return "hex", strings.Join(parts, " ")
}

func printable(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' {
			return false
		}
	}
	return true
}
