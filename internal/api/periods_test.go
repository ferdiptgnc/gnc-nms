package api

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/availability"
	"gncnms/internal/store"
)

// recorderEnv wires a real recorder as the server's removal hook and gives the
// returned device an open down period.
func recorderEnv(t *testing.T) (*env, store.Device) {
	t.Helper()
	e := newEnv(t)
	rec := availability.NewRecorder(e.st, time.Minute, time.UTC, nil)
	e.s.DeviceRemoved = func(ctx context.Context, id int64) { rec.Removed(ctx, id, time.Now()) }
	d := e.device(e.tA.ID, "10.1.0.1")
	rec.Observe(context.Background(), d, "down", "timeout", time.Now().Add(-time.Hour))
	if _, open, err := e.st.Periods.OpenStatus(context.Background(), d.ID); err != nil || !open {
		t.Fatalf("seed period: %v %v", open, err)
	}
	return e, d
}

func TestDisableClosesPeriod(t *testing.T) {
	e, d := recorderEnv(t)
	_, c := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	if code, body := e.do(c, "PATCH", fmt.Sprintf("/api/v1/devices/%d", d.ID), map[string]any{"disabled": true}); code != 200 {
		t.Fatalf("patch: %d %s", code, body)
	}
	if st, open, err := e.st.Periods.OpenStatus(context.Background(), d.ID); err != nil || open {
		t.Fatalf("open period after disable: %q %v %v", st, open, err)
	}
}

func TestDeleteClosesPeriod(t *testing.T) {
	e, d := recorderEnv(t)
	ctx := context.Background()
	path := fmt.Sprintf("/api/v1/devices/%d", d.ID)
	_, viewer := e.user("viewer@alpha.example", auth.RoleTenantViewer, &e.tA.ID)
	if code, _ := e.do(viewer, "DELETE", path, nil); code != 403 {
		t.Fatalf("viewer delete: %d", code)
	}
	if _, open, _ := e.st.Periods.OpenStatus(ctx, d.ID); !open {
		t.Fatal("a refused delete closed the period")
	}
	_, c := e.user("admin@alpha.example", auth.RoleTenantAdmin, &e.tA.ID)
	if code, body := e.do(c, "DELETE", path, nil); code != 200 {
		t.Fatalf("delete: %d %s", code, body)
	}
	ps, err := e.st.Periods.Range(ctx, []int64{e.tA.ID}, time.Now().Add(-2*time.Hour), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].EndedAt == nil || ps[0].DeviceID != nil || ps[0].Hostname != d.Hostname {
		t.Fatalf("history after delete = %+v, want one closed period of %s", ps, d.Hostname)
	}
}
