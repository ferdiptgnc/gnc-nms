package routerostest_test

import (
	"maps"
	"testing"
	"time"

	"gncnms/internal/routeros"
	"gncnms/internal/routeros/routerostest"
)

func TestDemoData(t *testing.T) {
	leases, pools, used, _ := routerostest.Demo()
	srv, err := routerostest.Start(routerostest.Options{
		User: "gnc-nms", Password: "gnc-demo-api",
		Leases: leases, Pools: pools, Used: used,
	})
	if err != nil {
		t.Fatalf("start fake router: %v", err)
	}
	t.Cleanup(func() { srv.Close() })
	conn, _, err := routeros.Dial(t.Context(), routeros.Config{
		Addr: srv.Addr(), User: "gnc-nms", Password: "gnc-demo-api", Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	gotLeases, err := conn.Leases(t.Context())
	if err != nil {
		t.Fatalf("Leases: %v", err)
	}
	bound := 0
	for _, l := range gotLeases {
		if l.Status == "bound" {
			bound++
		}
	}
	if len(gotLeases) != 5 || bound != 4 {
		t.Errorf("leases = %d (%d bound), want 5 (4 bound)", len(gotLeases), bound)
	}

	gotPools, err := conn.Pools(t.Context())
	if err != nil {
		t.Fatalf("Pools: %v", err)
	}
	sizes := map[string]int{}
	for _, p := range gotPools {
		sizes[p.Name] = p.Size
	}
	if want := (map[string]int{"pool-kantor": 245, "pool-tamu": 11}); !maps.Equal(sizes, want) {
		t.Errorf("pools = %v, want %v", sizes, want)
	}

	gotUsed, err := conn.PoolsUsed(t.Context())
	if err != nil {
		t.Fatalf("PoolsUsed: %v", err)
	}
	if want := (map[string]int{"pool-kantor": 4, "pool-tamu": 10}); !maps.Equal(gotUsed, want) {
		t.Errorf("used = %v, want %v", gotUsed, want)
	}
}
