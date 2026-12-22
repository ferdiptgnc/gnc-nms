package routeros_test

import (
	"testing"
	"time"

	"gncnms/internal/routeros"
)

func TestParseDuration(t *testing.T) {
	cases := []struct {
		in   string
		want time.Duration
		ok   bool
	}{
		{"6h12m3s", 6*time.Hour + 12*time.Minute + 3*time.Second, true},
		{"1d2h", 26 * time.Hour, true},
		{"1w", 168 * time.Hour, true},
		{"3m10s", 3*time.Minute + 10*time.Second, true},
		{"500ms", 500 * time.Millisecond, true},
		{"1d03:04:05", 27*time.Hour + 4*time.Minute + 5*time.Second, true},
		{"00:05:00", 5 * time.Minute, true},
		{"never", 0, false},
		{"", 0, false},
		{"abc", 0, false},
	}
	for _, c := range cases {
		got, ok := routeros.ParseDuration(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseDuration(%q) = (%v, %v), want (%v, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestPoolSize(t *testing.T) {
	cases := []struct {
		in      string
		want    int
		wantErr bool
	}{
		{"10.0.0.1-10.0.0.27,10.0.0.32-10.0.0.47", 43, false},
		{"10.10.1.10-10.10.1.254", 245, false},
		{"192.168.1.0/24", 256, false},
		{"10.0.0.5", 1, false},
		{"10.0.0.9-10.0.0.1", 0, true},
		{"bad", 0, true},
		{"fd00::1-fd00::9", 0, true},
	}
	for _, c := range cases {
		got, err := routeros.PoolSize(c.in)
		if (err != nil) != c.wantErr {
			t.Errorf("PoolSize(%q) error = %v, want error %v", c.in, err, c.wantErr)
			continue
		}
		if !c.wantErr && got != c.want {
			t.Errorf("PoolSize(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}
