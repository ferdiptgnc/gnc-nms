// Package config loads GNC NMS settings from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime settings.
type Config struct {
	DatabaseURL   string
	VMURL         string
	Listen        string
	SecretKey     []byte
	AdminEmail    string
	AdminPassword string
	PollInterval  time.Duration
	PollWorkers   int
	// CustomWorkers bounds concurrent custom-poller device sessions.
	CustomWorkers int
	// PollerMaxSeries caps custom-poller series per device.
	PollerMaxSeries int
	// NotifyAllowNets are internal networks notification channels may still reach.
	NotifyAllowNets []netip.Prefix
	// ClientRetention is how long a client row is kept after it was last seen.
	ClientRetention time.Duration
	// Timezone is where availability reports cut their days.
	Timezone *time.Location
	// ForecastInterval is how often the capacity forecast is recomputed.
	ForecastInterval time.Duration
	// TopologyInterval is how often neighbour tables are collected.
	TopologyInterval time.Duration
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

// Load reads configuration from the environment and validates it.
func Load() (Config, error) {
	c := Config{
		DatabaseURL:   env("GNC_DATABASE_URL", ""),
		VMURL:         env("GNC_VM_URL", "http://127.0.0.1:8428"),
		Listen:        env("GNC_LISTEN", ":8080"),
		AdminEmail:    env("GNC_ADMIN_EMAIL", ""),
		AdminPassword: env("GNC_ADMIN_PASSWORD", ""),
	}
	if c.DatabaseURL == "" {
		return c, errors.New("GNC_DATABASE_URL is required")
	}
	key, err := base64.StdEncoding.DecodeString(env("GNC_SECRET_KEY", ""))
	if err != nil {
		return c, fmt.Errorf("GNC_SECRET_KEY must be base64: %w", err)
	}
	if len(key) != 32 {
		return c, fmt.Errorf("GNC_SECRET_KEY must decode to 32 bytes, got %d", len(key))
	}
	c.SecretKey = key
	if c.PollInterval, err = time.ParseDuration(env("GNC_POLL_INTERVAL", "60s")); err != nil || c.PollInterval < time.Second {
		return c, fmt.Errorf("invalid GNC_POLL_INTERVAL")
	}
	if c.PollWorkers, err = strconv.Atoi(env("GNC_POLL_WORKERS", "64")); err != nil || c.PollWorkers < 1 {
		return c, fmt.Errorf("invalid GNC_POLL_WORKERS")
	}
	if c.CustomWorkers, err = strconv.Atoi(env("GNC_CUSTOM_WORKERS", "8")); err != nil || c.CustomWorkers < 1 {
		return c, fmt.Errorf("invalid GNC_CUSTOM_WORKERS (minimum 1)")
	}
	if c.PollerMaxSeries, err = strconv.Atoi(env("GNC_POLLER_MAX_SERIES", "2000")); err != nil || c.PollerMaxSeries < 100 {
		return c, fmt.Errorf("invalid GNC_POLLER_MAX_SERIES (minimum 100)")
	}
	if c.ClientRetention, err = time.ParseDuration(env("GNC_CLIENT_RETENTION", "720h")); err != nil || c.ClientRetention < time.Hour {
		return c, fmt.Errorf("invalid GNC_CLIENT_RETENTION (minimum 1h)")
	}
	if c.ForecastInterval, err = time.ParseDuration(env("GNC_FORECAST_INTERVAL", "1h")); err != nil || c.ForecastInterval < 15*time.Minute {
		return c, fmt.Errorf("invalid GNC_FORECAST_INTERVAL (minimum 15m)")
	}
	if c.TopologyInterval, err = time.ParseDuration(env("GNC_TOPOLOGY_INTERVAL", "30m")); err != nil || c.TopologyInterval < 5*time.Minute {
		return c, fmt.Errorf("invalid GNC_TOPOLOGY_INTERVAL (minimum 5m)")
	}
	// Unlike other settings, set-but-empty is not the default here.
	tz, ok := os.LookupEnv("GNC_TIMEZONE")
	if !ok {
		tz = "Asia/Jakarta"
	}
	// Go accepts both, but neither is a zone the database and browser know.
	if tz == "" || tz == "Local" {
		return c, fmt.Errorf("invalid GNC_TIMEZONE %q: give an IANA zone name such as Asia/Jakarta, or leave it unset", tz)
	}
	if c.Timezone, err = time.LoadLocation(tz); err != nil {
		return c, fmt.Errorf("invalid GNC_TIMEZONE %q: %w", tz, err)
	}
	if c.NotifyAllowNets, err = notifyAllowNets(); err != nil {
		return c, err
	}
	return c, nil
}

// notifyAllowNets parses GNC_NOTIFY_ALLOW_NETS: comma-separated CIDRs or
// bare addresses.
func notifyAllowNets() ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.Split(env("GNC_NOTIFY_ALLOW_NETS", ""), ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if p, err := netip.ParsePrefix(f); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, fmt.Errorf("invalid GNC_NOTIFY_ALLOW_NETS entry %q", f)
		}
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}
