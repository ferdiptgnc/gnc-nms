package api

import (
	"net/http"

	"gncnms/internal/alerting"
)

// deviceThresholds returns the alert thresholds that apply to a device, for
// drawing them on its charts.
func (s *Server) deviceThresholds(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	rules, err := s.Store.Rules.Enabled(r.Context(), d.TenantID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, alerting.Thresholds(rules, d))
}
