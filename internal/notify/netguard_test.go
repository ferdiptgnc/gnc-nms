package notify

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"sync/atomic"
	"testing"
)

// The other notifier tests talk to httptest servers on loopback.
func TestMain(m *testing.M) {
	AllowNetworks([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")})
	os.Exit(m.Run())
}

func TestPermittedAddresses(t *testing.T) {
	AllowNetworks(nil)
	t.Cleanup(func() {
		AllowNetworks([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")})
	})
	for _, s := range []string{"127.0.0.1", "10.0.0.1", "172.16.5.4", "192.168.1.1", "169.254.169.254", "100.64.0.1",
		"0.0.0.0", "0.1.2.3", "::1", "fe80::1", "fc00::1", "::ffff:10.0.0.1", "224.0.0.1", "::"} {
		if permitted(netip.MustParseAddr(s)) {
			t.Errorf("%s must be refused", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "1.1.1.1", "149.154.167.220", "2001:4860:4860::8888"} {
		if !permitted(netip.MustParseAddr(s)) {
			t.Errorf("%s must be permitted", s)
		}
	}
	AllowNetworks([]netip.Prefix{netip.MustParsePrefix("10.20.0.0/24")})
	if !permitted(netip.MustParseAddr("10.20.0.7")) || permitted(netip.MustParseAddr("10.20.1.7")) {
		t.Error("allow list must open exactly 10.20.0.0/24")
	}
}

func TestNotifierRefusesInternalAddresses(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	smtp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer smtp.Close()
	smtpPort := smtp.Addr().(*net.TCPAddr).Port

	AllowNetworks(nil)
	t.Cleanup(func() {
		AllowNetworks([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")})
	})
	m := Message{Title: "t", Body: "b"}
	chans := []Channel{
		Webhook{URL: srv.URL + "/api/v1/admin/tsdb/delete_series?match[]=up"},
		WhatsAppGateway{URL: srv.URL, Method: "GET"},
		Telegram{BotToken: "x", ChatID: "1", BaseURL: srv.URL},
		WhatsAppCloud{Token: "x", PhoneNumberID: "1", To: "62811", BaseURL: srv.URL},
		Email{Host: "127.0.0.1", Port: smtpPort, From: "a@b.c", To: "d@e.f"},
	}
	for i, err := range Dispatch(context.Background(), chans, m) {
		if !errors.Is(err, errBlockedAddr) {
			t.Errorf("channel %d (%T): want errBlockedAddr, got %v", i, chans[i], err)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("internal server was reached %d times", n)
	}

	AllowNetworks([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
	if err := (Webhook{URL: srv.URL}).Send(context.Background(), m); err != nil {
		t.Fatalf("allowed network: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatal("allowed network must be reachable")
	}
}
