// Package api is the JSON REST API (/api/v1), the live event stream and the
// embedded web UI. Every handler resolves objects through the caller's
// tenant scope first (other tenants' objects are 404), then checks the role
// (403).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"gncnms/internal/auth"
	"gncnms/internal/metrics"
	"gncnms/internal/mib"
	"gncnms/internal/pollerpack"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// Grapher answers chart queries (metrics.VM in production).
type Grapher interface {
	Range(ctx context.Context, q metrics.Query) ([]metrics.Series, error)
	// Sparklines takes no tenant: the caller must pass only device ids it has
	// checked against the user's scope.
	Sparklines(ctx context.Context, deviceIDs []int64, kind string, start, end time.Time, step time.Duration) (map[int64][][2]float64, error)
}

// Server holds the API dependencies. Optional hooks may be nil.
type Server struct {
	Store    *store.Store
	Sessions *auth.Sessions
	Graph    Grapher
	Hub      *Hub
	Static   fs.FS // built web UI (web/dist)
	Log      *slog.Logger
	// Timezone is where availability reports cut their days and forecasts are
	// dated; nil means UTC.
	Timezone *time.Location
	// Now is the clock of the availability reports; nil means time.Now.
	Now func() time.Time

	// PollNow polls one device immediately (scheduler.PollNow).
	PollNow func(ctx context.Context, deviceID int64) error
	// CollectNow reads a device's RouterOS API data immediately.
	CollectNow func(ctx context.Context, deviceID int64) error
	// Discover runs a stored discovery job in the background.
	Discover func(job store.DiscoveryJob)
	// RulesChanged tells the alert engine to reload a tenant's rules.
	RulesChanged func(tenantID int64)
	// PollersChanged tells the custom-poll scheduler to rebuild its jobs.
	PollersChanged func()
	// DeviceRemoved closes the availability history of a device that is being
	// disabled or deleted (recorder.Removed).
	DeviceRemoved func(ctx context.Context, deviceID int64)
	// SNMP opens a session to a device for walks and poller tests.
	SNMP func(ctx context.Context, d store.Device) (snmpx.Client, error)
	// MIB is the shared OID name index.
	MIB *mib.Holder
	// ForecastInterval is how often the forecasts are recomputed; a result
	// older than 3 of them is stale. Zero means 1h.
	ForecastInterval time.Duration
	// RunForecast asks for a recomputation of the capacity forecasts; it
	// does not wait for it.
	RunForecast func(ctx context.Context) error
	// Templates are the ready-made alert rules from the poller packs.
	Templates []pollerpack.Template

	limiterOnce sync.Once
	limiter     *loginLimiter
	probes      *probeLimiter
	live        *liveReads
	mibMu       sync.Mutex // serialises MIB uploads and deletes
}

func (s *Server) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Handler builds the HTTP handler.
func (s *Server) Handler() http.Handler {
	s.limiterOnce.Do(func() { s.limiter, s.probes, s.live = newLoginLimiter(), newProbeLimiter(), newLiveReads() })
	if s.Hub == nil {
		s.Hub = NewHub()
	}
	r := chi.NewRouter()
	r.Use(securityHeaders)
	r.Route("/api/v1", func(r chi.Router) {
		r.Use(apiGuard)
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) { fail(w, http.StatusNotFound, "tidak ditemukan") })
		r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
			fail(w, http.StatusMethodNotAllowed, "metode tidak diizinkan")
		})
		r.Post("/auth/login", s.login)
		r.Group(func(r chi.Router) {
			r.Use(auth.Require(s.Sessions, s.Store.Users))
			r.Post("/auth/logout", s.logout)
			r.Get("/me", s.me)
			r.Patch("/me", s.updateMe)

			r.Get("/tenants", s.listTenants)
			r.Post("/tenants", s.createTenant)
			r.Patch("/tenants/{id}", s.updateTenant)
			r.Delete("/tenants/{id}", s.deleteTenant)

			r.Get("/users", s.listUsers)
			r.Post("/users", s.createUser)
			r.Patch("/users/{id}", s.updateUser)
			r.Delete("/users/{id}", s.deleteUser)

			r.Get("/credentials", s.listCredentials)
			r.Post("/credentials", s.createCredential)
			r.Delete("/credentials/{id}", s.deleteCredential)

			r.Get("/api-credentials", s.listAPICredentials)
			r.Post("/api-credentials", s.createAPICredential)
			r.Delete("/api-credentials/{id}", s.deleteAPICredential)

			r.Get("/devices", s.listDevices)
			r.Post("/devices", s.createDevice)
			r.Get("/devices/sparklines", s.sparklines)
			r.Get("/devices/{id}", s.getDevice)
			r.Patch("/devices/{id}", s.updateDevice)
			r.Delete("/devices/{id}", s.deleteDevice)
			r.Post("/devices/{id}/poll", s.pollDevice)
			r.Post("/devices/{id}/api-pin/reset", s.resetAPIPin)
			r.Get("/devices/{id}/ports", s.devicePorts)
			r.Get("/devices/{id}/ports/{ifIndex}/live", s.portLive)
			r.Get("/devices/{id}/neighbors", s.deviceNeighbors)
			r.Get("/devices/{id}/sensors", s.deviceSensors)
			r.Get("/devices/{id}/thresholds", s.deviceThresholds)
			r.Get("/devices/{id}/events", s.deviceEvents)
			r.Get("/devices/{id}/graph", s.deviceGraph)
			r.Get("/devices/{id}/pollers", s.devicePollers)
			r.Get("/devices/{id}/poller-rows", s.devicePollerRows)
			r.Post("/devices/{id}/snmp/walk", s.snmpWalk)
			r.Get("/devices/{id}/clients", s.deviceClients)
			r.Get("/clients", s.searchClients)
			r.Get("/search", s.search)

			r.Get("/topology", s.topology)
			r.Put("/topology/layout", s.saveTopologyLayout)

			r.Get("/pollers", s.listPollers)
			r.Post("/pollers", s.createPoller)
			r.Get("/pollers/available", s.availablePollers)
			r.Patch("/pollers/{id}", s.updatePoller)
			r.Delete("/pollers/{id}", s.deletePoller)
			r.Post("/pollers/{id}/copy", s.copyPoller)
			r.Post("/pollers/test", s.pollerTest)

			r.Get("/mibs", s.listMibs)
			r.Post("/mibs", s.uploadMib)
			r.Get("/mibs/resolve", s.resolveMib)
			r.Delete("/mibs/{id}", s.deleteMib)

			r.Get("/dashboard", s.dashboard)
			r.Get("/events", s.listEvents)

			r.Get("/availability", s.listAvailability)
			r.Get("/availability/{tenantId}", s.tenantAvailability)
			r.Get("/availability.csv", s.availabilityCSV)

			r.Get("/forecasts", s.listForecasts)
			r.Post("/forecasts/run", s.runForecasts)

			r.Get("/alerts", s.listAlerts)
			r.Post("/alerts/{id}/ack", s.ackAlert)

			r.Get("/rules", s.listRules)
			r.Get("/rules/templates", s.listRuleTemplates)
			r.Put("/rules/templates/{key}", s.setRuleTemplate)
			r.Post("/rules", s.createRule)
			r.Patch("/rules/{id}", s.updateRule)
			r.Delete("/rules/{id}", s.deleteRule)

			r.Get("/channels", s.listChannels)
			r.Post("/channels", s.createChannel)
			r.Patch("/channels/{id}", s.updateChannel)
			r.Delete("/channels/{id}", s.deleteChannel)
			r.Post("/channels/{id}/test", s.testChannel)

			r.Get("/discovery", s.listDiscovery)
			r.Post("/discovery", s.createDiscovery)

			r.Get("/audit", s.listAudit)
			r.Get("/stream", s.stream)
		})
	})
	r.NotFound(s.static)
	return r
}

// securityHeaders sets conservative browser protections.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		next.ServeHTTP(w, r)
	})
}

// apiGuard limits bodies and rejects cross-origin state changes (CSRF).
func apiGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(1 << 20)
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/mibs" {
			limit = 3 << 20 // a 2 MB MIB file plus JSON escaping
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					fail(w, http.StatusForbidden, "origin tidak diizinkan")
					return
				}
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// storeFail maps store errors to HTTP answers.
func (s *Server) storeFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "tidak ditemukan")
	case errors.Is(err, store.ErrParentCycle):
		fail(w, http.StatusBadRequest, "perangkat induk membentuk lingkaran")
	case errors.Is(err, store.ErrInvalid):
		fail(w, http.StatusBadRequest, "data tidak valid")
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusConflict, "data sudah ada")
	default:
		s.log().Error("api", "err", err)
		fail(w, http.StatusInternalServerError, "kesalahan server")
	}
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "JSON tidak valid")
		return false
	}
	return true
}

func idParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusNotFound, "tidak ditemukan")
		return 0, false
	}
	return id, true
}

func principal(r *http.Request) auth.Principal {
	p, _ := auth.FromContext(r.Context())
	return p
}

// viewScope is the caller's scope for list endpoints, narrowed to the
// tenant named by ?tenant=N (the staff tenant picker). Narrowing never
// widens: a tenant outside the caller's scope yields an empty scope.
func viewScope(r *http.Request) store.Scope {
	sc := principal(r).Scope
	tid, err := strconv.ParseInt(r.URL.Query().Get("tenant"), 10, 64)
	if err != nil || tid <= 0 {
		return sc
	}
	if !sc.Allows(tid) {
		return store.Scope{TenantIDs: []int64{}}
	}
	return store.Scope{TenantIDs: []int64{tid}}
}

func forbidden(w http.ResponseWriter) { fail(w, http.StatusForbidden, "akses ditolak") }

// tenantFor resolves the tenant of a new object: the requested one (must be
// in scope), else the caller's own tenant, else the only tenant in scope.
func tenantFor(w http.ResponseWriter, p auth.Principal, requested int64) (int64, bool) {
	switch {
	case requested != 0:
		if !p.Scope.Allows(requested) {
			fail(w, http.StatusNotFound, "pelanggan tidak ditemukan")
			return 0, false
		}
		return requested, true
	case p.User.TenantID != nil:
		return *p.User.TenantID, true
	case len(p.Scope.TenantIDs) == 1:
		return p.Scope.TenantIDs[0], true
	}
	fail(w, http.StatusBadRequest, "tenant_id wajib diisi")
	return 0, false
}

// audit records a successful write.
func (s *Server) audit(r *http.Request, tenantID int64, action, target string) {
	p := principal(r)
	var uid, tid *int64
	if p.User.ID != 0 {
		uid = &p.User.ID
	}
	if tenantID != 0 {
		tid = &tenantID
	}
	if err := s.Store.Audit.Add(context.WithoutCancel(r.Context()), uid, tid, action, target); err != nil {
		s.log().Warn("audit", "err", err)
	}
}

func target(kind string, id int64, name string) string {
	return fmt.Sprintf("%s:%d %s", kind, id, name)
}

func queryInt(r *http.Request, k string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil {
		return v
	}
	return def
}
