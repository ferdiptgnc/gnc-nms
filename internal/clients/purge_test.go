package clients

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"gncnms/internal/store"
)

func TestRunPurgeRemovesOldRowsAtStart(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for mac, age := range map[string]time.Duration{"3c:22:fb:1a:2b:01": 31 * 24 * time.Hour, "3c:22:fb:1a:2b:02": time.Hour} {
		if err := e.st.Clients.Sync(ctx, store.ClientSync{TenantID: e.tenant.ID, DeviceID: e.dev.ID, Source: "dhcp",
			At: time.Now().Add(-age), Seen: []store.ClientSeen{{MAC: mac}}}); err != nil {
			t.Fatal(err)
		}
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunPurge(runCtx, e.st, 720*time.Hour, time.Hour, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("RunPurge did not stop when its context was cancelled")
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		rows, err := e.st.Clients.Search(ctx, store.Scope{All: true}, store.ClientQuery{})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 1 && rows[0].MAC == "3c:22:fb:1a:2b:02" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("rows after 2s: %+v", rows)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
