package clients

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"gncnms/internal/custompoll"
	"gncnms/internal/store"
)

// Feeding pollers with the field names and hidden flags of
// pollerpack/packs/mikrotik.yaml.
func feedPoller(source string, fields ...store.PollerField) store.Poller {
	return store.Poller{Definition: store.PollerDefinition{FeedsClients: source, Fields: fields}}
}

func field(name string) store.PollerField  { return store.PollerField{Name: name} }
func hidden(name string) store.PollerField { return store.PollerField{Name: name, Hidden: true} }

var (
	hotspotPoller = feedPoller("hotspot", field("user"), field("ip"), field("mac"), field("connected"),
		hidden("valid_until"), field("bytes_in"), field("bytes_out"))
	wirelessPoller = feedPoller("wireless", field("mac"), hidden("iface"), field("radio"), field("signal"),
		field("snr"), field("tx_rate"), field("rx_rate"), field("uptime"))
)

// feed runs Feed for one poller run on the env's device.
func (e *env) feed(t *testing.T, p store.Poller, at time.Time, r custompoll.RunResult) {
	t.Helper()
	if err := Feed(context.Background(), e.st, custompoll.Outcome{Device: e.dev, Poller: p, Result: r, At: at}); err != nil {
		t.Fatal(err)
	}
}

func rows(values ...map[string]any) custompoll.RunResult {
	var r custompoll.RunResult
	for _, v := range values {
		r.Rows = append(r.Rows, custompoll.Row{Values: v})
	}
	return r
}

type fedRow struct {
	Source, MAC, Name string
	IP                *string
	Detail            map[string]any
	ExpiresAt         *time.Time
}

// onlyClient returns the single stored client.
func (e *env) onlyClient(t *testing.T) fedRow {
	t.Helper()
	if n := e.count(t, "true"); n != 1 {
		t.Fatalf("%d rows", n)
	}
	var r fedRow
	if err := e.st.Pool().QueryRow(context.Background(),
		"SELECT source, mac, name, host(ip), detail, expires_at FROM clients").
		Scan(&r.Source, &r.MAC, &r.Name, &r.IP, &r.Detail, &r.ExpiresAt); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestFeedHotspot(t *testing.T) {
	e := newEnv(t)
	e.feed(t, hotspotPoller, now, rows(map[string]any{"user": "budi", "ip": "10.5.0.41", "mac": "A4:83:E7:09:00:01",
		"connected": 3900.0, "valid_until": 600.0, "bytes_in": 1234.0, "bytes_out": nil}))

	r := e.onlyClient(t)
	if r.Source != "hotspot" || r.Name != "budi" || r.IP == nil || *r.IP != "10.5.0.41" ||
		r.MAC != "a4:83:e7:09:00:01" || r.ExpiresAt != nil {
		t.Fatalf("row = %+v", r)
	}
	if want := map[string]any{"connected": 3900.0, "bytes_in": 1234.0}; !maps.Equal(r.Detail, want) {
		t.Fatalf("detail = %v, want %v", r.Detail, want)
	}
	if s := e.sources(t); len(s) != 1 || s[0].Source != "hotspot" || s[0].LastOKAt == nil || !s[0].LastOKAt.Equal(now) {
		t.Fatalf("sources = %+v", s)
	}
}

func TestFeedWirelessNameFromRadio(t *testing.T) {
	e := newEnv(t)
	e.feed(t, wirelessPoller, now, rows(map[string]any{"mac": "64:D1:54:AA:00:02", "iface": "7",
		"radio": "AP-Lantai2", "signal": -61.0}))

	r := e.onlyClient(t)
	if r.Source != "wireless" || r.Name != "AP-Lantai2" || r.IP != nil || r.MAC != "64:d1:54:aa:00:02" {
		t.Fatalf("row = %+v", r)
	}
	if want := map[string]any{"signal": -61.0}; !maps.Equal(r.Detail, want) {
		t.Fatalf("detail = %v, want %v", r.Detail, want)
	}
}

// Text and addresses a device may send that PostgreSQL would refuse must not
// lose the list.
func TestFeedToleratesBadDeviceText(t *testing.T) {
	e := newEnv(t)
	e.feed(t, hotspotPoller, now, rows(map[string]any{"user": "budi\xe9\x00", "ip": "bukan-ip",
		"mac": "a4:83:e7:09:00:01", "connected": "lama\x00"}))

	r := e.onlyClient(t)
	if r.Name != "budi" || r.IP != nil || r.Detail["connected"] != "lama" {
		t.Fatalf("row = %+v", r)
	}
}

func TestFeedSkipsRowsWithoutMAC(t *testing.T) {
	e := newEnv(t)
	e.feed(t, hotspotPoller, now, rows(
		map[string]any{"user": "kosong", "mac": ""},
		map[string]any{"user": "rusak", "mac": "bukan-mac"},
		map[string]any{"user": "hilang", "mac": nil},
		map[string]any{"user": "budi", "mac": "a4:83:e7:09:00:01"},
	))
	if r := e.onlyClient(t); r.Name != "budi" {
		t.Fatalf("row = %+v", r)
	}
}

func TestFeedIgnoresOtherPollers(t *testing.T) {
	e := newEnv(t)
	e.feed(t, feedPoller("", field("mac")), now, rows(map[string]any{"mac": "a4:83:e7:09:00:01"}))
	e.feed(t, feedPoller("", field("mac")), now, custompoll.RunResult{Err: errors.New("timeout")})
	if n, s := e.count(t, "true"), e.sources(t); n != 0 || len(s) != 0 {
		t.Fatalf("%d rows, sources = %+v", n, s)
	}
}

func TestFeedFailedRun(t *testing.T) {
	e := newEnv(t)
	e.feed(t, hotspotPoller, now, rows(map[string]any{"user": "budi", "mac": "a4:83:e7:09:00:01"}))
	e.feed(t, hotspotPoller, now.Add(time.Minute), custompoll.RunResult{Err: errors.New("timeout")})

	if n := e.count(t, "connected AND name='budi'"); n != 1 {
		t.Fatalf("%d rows", n)
	}
	if s := e.sources(t); len(s) != 1 || s[0].Source != "hotspot" || s[0].LastError != "timeout" ||
		s[0].LastOKAt == nil || !s[0].LastOKAt.Equal(now) {
		t.Fatalf("sources = %+v", s)
	}
}

func TestFeedTruncatedRunDisconnectsNobody(t *testing.T) {
	e := newEnv(t)
	a := map[string]any{"mac": "a4:83:e7:09:00:0a"}
	b := map[string]any{"mac": "a4:83:e7:09:00:0b"}
	e.feed(t, hotspotPoller, now, rows(a, b))
	cut := rows(a)
	cut.Truncated = true
	e.feed(t, hotspotPoller, now.Add(time.Minute), cut)
	if n := e.count(t, "connected"); n != 2 {
		t.Fatalf("%d connected rows", n)
	}
	// A full list does disconnect the missing client.
	e.feed(t, hotspotPoller, now.Add(2*time.Minute), rows(a))
	if n := e.count(t, "connected"); n != 1 {
		t.Fatalf("%d connected rows", n)
	}
}
