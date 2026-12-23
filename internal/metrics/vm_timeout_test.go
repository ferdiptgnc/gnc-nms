package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestVMTimeouts(t *testing.T) {
	if got := NewVM("http://vm").hc.Timeout; got != 15*time.Second {
		t.Fatalf("chart client timeout %v", got)
	}
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	vm := NewVMWithTimeout(srv.URL+"/", 50*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	now := time.Now()
	start := time.Now()
	if _, err := vm.QueryRange(ctx, "up", now, now, time.Minute); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
}
