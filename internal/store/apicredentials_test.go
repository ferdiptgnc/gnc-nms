package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gncnms/internal/secret"
	"gncnms/internal/store"
	"gncnms/internal/testutil"
)

func apiCred(t *testing.T, s *store.Store, tenantID int64) store.APICredential {
	t.Helper()
	c, err := s.APICredentials.Create(context.Background(), only(tenantID), store.APICredential{
		TenantID: tenantID, Name: "Router kantor", User: "gnc-nms", Password: "rahasia-123"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAPICredentialStoreScopedAndSealed(t *testing.T) {
	box, _ := secret.New(make([]byte, 32))
	pool := testutil.NewDB(t)
	s := store.New(pool, box)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	c := apiCred(t, s, a.ID)

	if list, err := s.APICredentials.List(ctx, only(b.ID)); err != nil || len(list) != 0 {
		t.Fatalf("list from other tenant: %v %v", list, err)
	}
	if list, err := s.APICredentials.List(ctx, only(a.ID)); err != nil || len(list) != 1 || list[0].ID != c.ID {
		t.Fatalf("list from own tenant: %v %v", list, err)
	}
	if _, err := s.APICredentials.Get(ctx, only(b.ID), c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("get from other tenant: err=%v, want ErrNotFound", err)
	}
	if err := s.APICredentials.Delete(ctx, only(b.ID), c.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete from other tenant: err=%v, want ErrNotFound", err)
	}
	if _, err := s.APICredentials.Create(ctx, only(a.ID), store.APICredential{TenantID: b.ID, Name: "x", User: "u", Password: "p"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("create in foreign tenant: err=%v, want ErrNotFound", err)
	}
	js, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(js), "rahasia-123") || strings.Contains(string(js), "gnc-nms") {
		t.Fatalf("secret in JSON: %s", js)
	}
	var raw string
	if err := pool.QueryRow(ctx, "SELECT secret_enc FROM api_credentials WHERE id=$1", c.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "rahasia-123") {
		t.Fatal("password stored in clear text")
	}
	got, err := s.APICredentials.Reveal(ctx, c.ID)
	if err != nil || got.User != "gnc-nms" || got.Password != "rahasia-123" || got.TenantID != a.ID {
		t.Fatalf("reveal: %+v %v", got, err)
	}
}

func TestAPICredentialDefaults(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, _ := twoTenants(t, s)
	base := store.APICredential{TenantID: a.ID, Name: "r", User: "u", Password: "p"}

	for _, tc := range []struct {
		mode, wantMode string
		wantPort       int
	}{
		{"", store.TLSPinned, 8729},
		{store.TLSPlain, store.TLSPlain, 8728},
	} {
		in := base
		in.TLSMode = tc.mode
		c, err := s.APICredentials.Create(ctx, only(a.ID), in)
		if err != nil || c.TLSMode != tc.wantMode || c.Port != tc.wantPort || c.Kind != "routeros" {
			t.Fatalf("mode %q: %+v %v", tc.mode, c, err)
		}
	}
	for name, mod := range map[string]func(*store.APICredential){
		"tls mode": func(c *store.APICredential) { c.TLSMode = "ssl" },
		"name":     func(c *store.APICredential) { c.Name = "" },
		"user":     func(c *store.APICredential) { c.User = "" },
		"password": func(c *store.APICredential) { c.Password = "" },
		"port":     func(c *store.APICredential) { c.Port = 70000 },
		"kind":     func(c *store.APICredential) { c.Kind = "ssh" },
	} {
		in := base
		mod(&in)
		if _, err := s.APICredentials.Create(ctx, only(a.ID), in); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("bad %s: err=%v, want ErrInvalid", name, err)
		}
	}
}

func TestDeviceAPICredentialSameTenant(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	foreign := apiCred(t, s, b.ID)
	own := apiCred(t, s, a.ID)

	_, err := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, IP: "10.0.0.1", APICredentialID: &foreign.ID}, store.WriteOpts{})
	if !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("create with foreign credential: err=%v, want ErrInvalid", err)
	}
	d, err := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, IP: "10.0.0.1", APICredentialID: &own.ID}, store.WriteOpts{})
	if err != nil || d.APICredentialID == nil || *d.APICredentialID != own.ID {
		t.Fatalf("create with own credential: %+v %v", d, err)
	}
	d.APICredentialID = &foreign.ID
	if _, err := s.Devices.Update(ctx, only(a.ID), d, store.WriteOpts{}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("update with foreign credential: err=%v, want ErrInvalid", err)
	}
	d.APICredentialID = nil
	if d, err = s.Devices.Update(ctx, only(a.ID), d, store.WriteOpts{}); err != nil || d.APICredentialID != nil {
		t.Fatalf("unassign: %+v %v", d, err)
	}
	d.APICredentialID = &own.ID
	if d, err = s.Devices.Update(ctx, only(a.ID), d, store.WriteOpts{}); err != nil || d.APICredentialID == nil || *d.APICredentialID != own.ID {
		t.Fatalf("assign by update: %+v %v", d, err)
	}
}

func TestDeviceAPIPin(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	a, b := twoTenants(t, s)
	c := apiCred(t, s, a.ID)
	d, err := s.Devices.Create(ctx, only(a.ID), store.Device{TenantID: a.ID, IP: "10.0.0.1", APICredentialID: &c.ID}, store.WriteOpts{})
	if err != nil {
		t.Fatal(err)
	}
	pinA, pinB, pinC := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	pin := func() string {
		t.Helper()
		got, err := s.Devices.Get(ctx, only(a.ID), d.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.APICertSHA256
	}
	for _, sha := range []string{pinA, pinB} {
		if err := s.Devices.SetAPIPin(ctx, d.ID, sha); err != nil {
			t.Fatal(err)
		}
		if got := pin(); got != pinA {
			t.Fatalf("after SetAPIPin(%s): pin=%q", sha[:1], got)
		}
	}
	in := d
	in.APICertSHA256 = pinC
	if _, err := s.Devices.Update(ctx, only(a.ID), in, store.WriteOpts{}); err != nil {
		t.Fatal(err)
	}
	if got := pin(); got != pinA {
		t.Fatalf("Update changed the pin: %q", got)
	}
	if err := s.Devices.ResetAPIPin(ctx, only(b.ID), d.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("reset from other tenant: err=%v, want ErrNotFound", err)
	}
	if got := pin(); got != pinA {
		t.Fatalf("foreign reset changed the pin: %q", got)
	}
	if err := s.Devices.ResetAPIPin(ctx, only(a.ID), d.ID); err != nil {
		t.Fatal(err)
	}
	if got := pin(); got != "" {
		t.Fatalf("pin after reset: %q", got)
	}
	if err := s.APICredentials.Delete(ctx, only(a.ID), c.ID); err != nil {
		t.Fatal(err)
	}
	got, err := s.Devices.Get(ctx, only(a.ID), d.ID)
	if err != nil || got.APICredentialID != nil {
		t.Fatalf("device after credential delete: %+v %v", got, err)
	}
}
