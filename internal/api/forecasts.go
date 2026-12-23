package api

import (
	"net/http"
	"time"

	"gncnms/internal/forecast"
	"gncnms/internal/store"
)

const (
	defaultForecasts = 200
	maxForecasts     = 1000
)

// forecastItem is one stored forecast plus what the web draws with it.
type forecastItem struct {
	store.Forecast
	Label string `json:"label"`
	// Intercept is the value of the fitted line at the first point.
	Intercept float64 `json:"intercept"`
}

func newForecastItem(f store.Forecast) forecastItem {
	// The job stores the very series it fitted, so the fit can be repeated.
	fit, _ := forecast.LinearFit(f.Points)
	return forecastItem{Forecast: f, Label: forecastLabel(f), Intercept: fit.Intercept}
}

// forecastLabel names the series of an item: the port or the pool. A memory
// item needs no name beyond its device.
func forecastLabel(f store.Forecast) string {
	switch f.Kind {
	case "pool":
		return f.Subject
	case "port":
		if f.PortName == "" {
			return f.Subject // "ifindex:<n>": the port row is gone
		}
		if f.PortAlias != "" && f.PortAlias != f.PortName {
			return f.PortName + " (" + f.PortAlias + ")"
		}
		return f.PortName
	}
	return ""
}

// listForecasts answers GET /forecasts?tenant=&kind=&limit=, soonest crossing
// first. A limit outside 1..1000 is clamped and an unreadable one is ignored,
// as on the other lists.
func (s *Server) listForecasts(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	switch kind {
	case "", "pool", "port", "memory":
	default:
		fail(w, http.StatusBadRequest, "jenis harus pool, port, atau memory")
		return
	}
	limit := min(max(queryInt(r, "limit", defaultForecasts), 1), maxForecasts)
	list, err := s.Store.Forecasts.List(r.Context(), viewScope(r), kind, limit)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	items := make([]forecastItem, len(list))
	for i, f := range list {
		items[i] = newForecastItem(f)
	}
	run, err := s.Store.Forecasts.RunStatus(r.Context(), viewScope(r))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	loc := s.Timezone
	if loc == nil {
		loc = time.UTC
	}
	interval := s.ForecastInterval
	if interval == 0 {
		interval = time.Hour
	}
	var computedAt *string
	stale := true
	if run.OKAt != nil {
		at := run.OKAt.In(loc).Format(time.RFC3339)
		computedAt = &at
		stale = run.Failed || time.Since(*run.OKAt) > 3*interval
	}
	writeJSON(w, http.StatusOK, map[string]any{"timezone": loc.String(), "computed_at": computedAt, "stale": stale, "items": items})
}

// runForecasts answers POST /forecasts/run: the job covers every tenant, so
// only the platform admin may start it.
func (s *Server) runForecasts(w http.ResponseWriter, r *http.Request) {
	if !isPlatformAdmin(principal(r)) {
		forbidden(w)
		return
	}
	if s.RunForecast == nil {
		fail(w, http.StatusServiceUnavailable, "prediksi tidak aktif")
		return
	}
	if err := s.RunForecast(r.Context()); err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, 0, "forecast.run", "forecast")
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}
