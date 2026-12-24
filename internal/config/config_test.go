package config

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"
)

func key(n int) string { return base64.StdEncoding.EncodeToString(make([]byte, n)) }

func TestLoadDefaults(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != ":8080" || c.PollInterval != 60*time.Second || c.PollWorkers != 64 {
		t.Fatalf("defaults wrong: %+v", c)
	}
	if len(c.SecretKey) != 32 || c.DatabaseURL != "postgres://x" {
		t.Fatalf("values wrong: %+v", c)
	}
}

func TestLoadRejectsShortKey(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(16))
	if _, err := Load(); err == nil {
		t.Fatal("expected error for 16-byte key")
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	t.Setenv("GNC_POLL_INTERVAL", "30s")
	t.Setenv("GNC_POLL_WORKERS", "8")
	t.Setenv("GNC_LISTEN", ":9000")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.PollInterval != 30*time.Second || c.PollWorkers != 8 || c.Listen != ":9000" {
		t.Fatalf("overrides wrong: %+v", c)
	}
}

func TestLoadNotifyAllowNets(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	t.Setenv("GNC_NOTIFY_ALLOW_NETS", " 10.20.0.0/24, 192.168.5.10 ,fd00::/8")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"10.20.0.0/24", "192.168.5.10/32", "fd00::/8"}
	if len(c.NotifyAllowNets) != len(want) {
		t.Fatalf("got %v, want %v", c.NotifyAllowNets, want)
	}
	for i, w := range want {
		if c.NotifyAllowNets[i].String() != w {
			t.Errorf("net %d = %s, want %s", i, c.NotifyAllowNets[i], w)
		}
	}
	t.Setenv("GNC_NOTIFY_ALLOW_NETS", "10.0.0.0/8,bukan-alamat")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GNC_NOTIFY_ALLOW_NETS") {
		t.Fatalf("want GNC_NOTIFY_ALLOW_NETS error, got %v", err)
	}
}

func TestLoadNotifyAllowNetsDefaultEmpty(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.NotifyAllowNets) != 0 {
		t.Fatalf("default must open nothing, got %v", c.NotifyAllowNets)
	}
}

func TestLoadCustomPollConfig(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.CustomWorkers != 8 || c.PollerMaxSeries != 2000 {
		t.Fatalf("defaults: workers %d, max series %d", c.CustomWorkers, c.PollerMaxSeries)
	}
	t.Setenv("GNC_CUSTOM_WORKERS", "3")
	t.Setenv("GNC_POLLER_MAX_SERIES", "500")
	if c, err = Load(); err != nil || c.CustomWorkers != 3 || c.PollerMaxSeries != 500 {
		t.Fatalf("overrides: %+v %v", c, err)
	}
	for k, v := range map[string]string{"GNC_CUSTOM_WORKERS": "0", "GNC_POLLER_MAX_SERIES": "99"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, v)
			if _, err := Load(); err == nil {
				t.Fatalf("%s=%s accepted", k, v)
			}
		})
	}
}

func TestClientRetentionConfig(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	t.Setenv("GNC_CLIENT_RETENTION", "")
	if c, err := Load(); err != nil || c.ClientRetention != 720*time.Hour {
		t.Fatalf("default: %v %v", c.ClientRetention, err)
	}
	t.Setenv("GNC_CLIENT_RETENTION", "48h")
	if c, err := Load(); err != nil || c.ClientRetention != 48*time.Hour {
		t.Fatalf("48h: %v %v", c.ClientRetention, err)
	}
	for _, v := range []string{"30m", "abc"} {
		t.Setenv("GNC_CLIENT_RETENTION", v)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GNC_CLIENT_RETENTION") {
			t.Fatalf("%s: want GNC_CLIENT_RETENTION error, got %v", v, err)
		}
	}
}

func TestLoadTimezone(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	t.Setenv("GNC_TIMEZONE", "") // restored after the test
	os.Unsetenv("GNC_TIMEZONE")
	if c, err := Load(); err != nil || c.Timezone.String() != "Asia/Jakarta" {
		t.Fatalf("default: %v %v", c.Timezone, err)
	}
	t.Setenv("GNC_TIMEZONE", "Europe/Berlin")
	if c, err := Load(); err != nil || c.Timezone.String() != "Europe/Berlin" {
		t.Fatalf("Europe/Berlin: %v %v", c.Timezone, err)
	}
	t.Setenv("GNC_TIMEZONE", "Nope/Zone")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GNC_TIMEZONE") {
		t.Fatalf("want GNC_TIMEZONE error, got %v", err)
	}
	// Go reads "Local" as the host's zone, which the database and the browser
	// cannot name, and "" as UTC.
	for _, bad := range []string{"Local", ""} {
		t.Setenv("GNC_TIMEZONE", bad)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GNC_TIMEZONE") {
			t.Fatalf("GNC_TIMEZONE=%q: want an error, got %v", bad, err)
		}
	}
}

func TestForecastIntervalConfig(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	t.Setenv("GNC_FORECAST_INTERVAL", "")
	if c, err := Load(); err != nil || c.ForecastInterval != time.Hour {
		t.Fatalf("default: %v %v", c.ForecastInterval, err)
	}
	t.Setenv("GNC_FORECAST_INTERVAL", "15m")
	if c, err := Load(); err != nil || c.ForecastInterval != 15*time.Minute {
		t.Fatalf("15m: %v %v", c.ForecastInterval, err)
	}
	for _, v := range []string{"14m59s", "0", "-1h", "abc"} {
		t.Setenv("GNC_FORECAST_INTERVAL", v)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GNC_FORECAST_INTERVAL") {
			t.Fatalf("%s: want GNC_FORECAST_INTERVAL error, got %v", v, err)
		}
	}
}

func TestTopologyIntervalConfig(t *testing.T) {
	t.Setenv("GNC_DATABASE_URL", "postgres://x")
	t.Setenv("GNC_SECRET_KEY", key(32))
	t.Setenv("GNC_TOPOLOGY_INTERVAL", "")
	if c, err := Load(); err != nil || c.TopologyInterval != 30*time.Minute {
		t.Fatalf("default: %v %v", c.TopologyInterval, err)
	}
	t.Setenv("GNC_TOPOLOGY_INTERVAL", "5m")
	if c, err := Load(); err != nil || c.TopologyInterval != 5*time.Minute {
		t.Fatalf("5m: %v %v", c.TopologyInterval, err)
	}
	for _, v := range []string{"4m", "0", "-1h", "abc"} {
		t.Setenv("GNC_TOPOLOGY_INTERVAL", v)
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "GNC_TOPOLOGY_INTERVAL") {
			t.Fatalf("%s: want GNC_TOPOLOGY_INTERVAL error, got %v", v, err)
		}
	}
}
