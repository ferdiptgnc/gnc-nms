package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gncnms/internal/alerting"
	"gncnms/internal/auth"
	"gncnms/internal/discovery"
	"gncnms/internal/notify"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// ---- SNMP credentials ----

func (s *Server) listCredentials(w http.ResponseWriter, r *http.Request) {
	cs, err := s.Store.Credentials.List(r.Context(), viewScope(r))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(cs))
}

func validAuth(a snmpx.Auth) string {
	switch a.Version {
	case "1", "2c":
		if a.Community == "" {
			return "community wajib diisi"
		}
	case "3":
		if a.User == "" {
			return "user SNMPv3 wajib diisi"
		}
		if a.AuthProto != "" && !slices.Contains([]string{"MD5", "SHA", "SHA224", "SHA256", "SHA384", "SHA512"}, a.AuthProto) {
			return "auth_proto tidak dikenal"
		}
		if a.PrivProto != "" && !slices.Contains([]string{"DES", "AES", "AES192", "AES256", "AES192C", "AES256C"}, a.PrivProto) {
			return "priv_proto tidak dikenal"
		}
		if a.PrivProto != "" && a.AuthProto == "" {
			return "priv_proto memerlukan auth_proto"
		}
		if (a.AuthProto != "" && len(a.AuthPass) < 8) || (a.PrivProto != "" && len(a.PrivPass) < 8) {
			return "kata sandi SNMPv3 minimal 8 karakter"
		}
	default:
		return "versi SNMP harus 1, 2c atau 3"
	}
	return ""
}

func (s *Server) createCredential(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	var in struct {
		TenantID int64  `json:"tenant_id"`
		Name     string `json:"name"`
		snmpx.Auth
	}
	if !decode(w, r, &in) {
		return
	}
	tid, ok := tenantFor(w, p, in.TenantID)
	if !ok {
		return
	}
	if !auth.CanWrite(p, tid) {
		forbidden(w)
		return
	}
	in.Auth.AuthProto, in.Auth.PrivProto = strings.ToUpper(in.Auth.AuthProto), strings.ToUpper(in.Auth.PrivProto)
	if msg := validAuth(in.Auth); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	c, err := s.Store.Credentials.Create(r.Context(), p.Scope, store.Credential{TenantID: tid, Name: strings.TrimSpace(in.Name), Auth: in.Auth})
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, tid, "credential.create", target("credential", c.ID, c.Name))
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) deleteCredential(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	c, err := s.Store.Credentials.Get(r.Context(), p.Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if !auth.CanWrite(p, c.TenantID) {
		forbidden(w)
		return
	}
	if err := s.Store.Credentials.Delete(r.Context(), p.Scope, id); err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, c.TenantID, "credential.delete", target("credential", c.ID, c.Name))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- RouterOS API credentials ----

// Responses carry store.APICredential, whose login is never serialised; no
// handler may call APICredentials.Reveal.

func (s *Server) listAPICredentials(w http.ResponseWriter, r *http.Request) {
	cs, err := s.Store.APICredentials.List(r.Context(), viewScope(r))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(cs))
}

func (s *Server) createAPICredential(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	var in struct {
		TenantID int64  `json:"tenant_id"`
		Name     string `json:"name"`
		User     string `json:"user"`
		Password string `json:"password"`
		Port     int    `json:"port"` // 0 takes the default of the mode
		TLSMode  string `json:"tls_mode"`
	}
	if !decode(w, r, &in) {
		return
	}
	tid, ok := tenantFor(w, p, in.TenantID)
	if !ok {
		return
	}
	if !auth.CanWrite(p, tid) {
		forbidden(w)
		return
	}
	var msg string
	switch {
	case in.User == "":
		msg = "username wajib diisi"
	case in.Password == "":
		msg = "password wajib diisi"
	case in.TLSMode != "" && in.TLSMode != store.TLSPinned && in.TLSMode != store.TLSPlain:
		msg = "mode harus tls_pinned atau plain"
	case in.Port < 0 || in.Port > 65535:
		msg = "port harus 1–65535"
	}
	if msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	c, err := s.Store.APICredentials.Create(r.Context(), p.Scope, store.APICredential{
		TenantID: tid, Name: strings.TrimSpace(in.Name), User: in.User, Password: in.Password, Port: in.Port, TLSMode: in.TLSMode})
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, tid, "api_credential.create", target("api_credential", c.ID, c.Name))
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) deleteAPICredential(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	c, err := s.Store.APICredentials.Get(r.Context(), p.Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if !auth.CanWrite(p, c.TenantID) {
		forbidden(w)
		return
	}
	if err := s.Store.APICredentials.Delete(r.Context(), p.Scope, id); err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, c.TenantID, "api_credential.delete", target("api_credential", c.ID, c.Name))
	w.WriteHeader(http.StatusNoContent)
}

// ---- alerts ----

func (s *Server) listAlerts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.AlertFilter{DeviceID: int64(queryInt(r, "device", 0)), Limit: queryInt(r, "limit", 200)}
	switch st := q.Get("state"); st {
	case "", "open":
		f.Open = true
	case "all":
	case "firing", "acknowledged", "resolved":
		f.State = st
	default:
		fail(w, http.StatusBadRequest, "state tidak dikenal")
		return
	}
	as, err := s.Store.Alerts.List(r.Context(), viewScope(r), f)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if err := s.addHeldDevices(r.Context(), principal(r), as); err != nil {
		s.storeFail(w, err)
		return
	}
	for i := range as {
		as[i].Target = alerting.TitleTarget(as[i].Title)
	}
	writeJSON(w, http.StatusOK, nonNil(as))
}

// addHeldDevices fills the root cause fields of open device_down alerts.
// Devices outside the caller's scope are only counted.
func (s *Server) addHeldDevices(ctx context.Context, p auth.Principal, as []store.Alert) error {
	isRoot := func(a store.Alert) bool {
		// the subject, not the rule: rule_id is empty once the rule is deleted
		return a.State != "resolved" && a.DeviceID != nil && strings.HasPrefix(a.Subject, alerting.KindDeviceDown+":")
	}
	var roots []int64
	for i := range as {
		as[i].HeldDevices = []store.HeldDevice{}
		if isRoot(as[i]) {
			roots = append(roots, *as[i].DeviceID)
		}
	}
	if len(roots) == 0 {
		return nil
	}
	held, err := s.Store.Devices.HeldBehind(ctx, roots)
	if err != nil {
		return err
	}
	for i := range as {
		if !isRoot(as[i]) {
			continue
		}
		for _, h := range held[*as[i].DeviceID] {
			if p.Scope.Allows(h.TenantID) {
				as[i].HeldDevices = append(as[i].HeldDevices, h)
			} else {
				as[i].HeldHidden++
			}
		}
	}
	return nil
}

func (s *Server) ackAlert(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	a, err := s.Store.Alerts.Get(r.Context(), p.Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if !auth.CanAck(p, a.TenantID) {
		forbidden(w)
		return
	}
	out, err := s.Store.Alerts.Ack(r.Context(), p.Scope, id, p.User.ID)
	if errors.Is(err, store.ErrInvalid) {
		fail(w, http.StatusConflict, "alert tidak sedang firing")
		return
	}
	if err != nil {
		s.storeFail(w, err)
		return
	}
	out.Target = alerting.TitleTarget(out.Title)
	s.audit(r, a.TenantID, "alert.ack", target("alert", a.ID, a.Title))
	s.Hub.Publish(Event{Type: "alert", TenantID: a.TenantID, Data: out})
	writeJSON(w, http.StatusOK, out)
}

// ---- alert rules ----

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	rs, err := s.Store.Rules.List(r.Context(), viewScope(r))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if t, _ := strconv.ParseInt(r.URL.Query().Get("tenant"), 10, 64); t != 0 {
		rs = slices.DeleteFunc(rs, func(x store.Rule) bool { return x.TenantID != t })
	}
	writeJSON(w, http.StatusOK, nonNil(rs))
}

func (s *Server) rulesChanged(tenantID int64) {
	if s.RulesChanged != nil {
		s.RulesChanged(tenantID)
	}
}

func (s *Server) createRule(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	in := store.Rule{Enabled: true, Severity: "warning"}
	if !decode(w, r, &in) {
		return
	}
	tid, ok := tenantFor(w, p, in.TenantID)
	if !ok {
		return
	}
	if !auth.CanWrite(p, tid) {
		forbidden(w)
		return
	}
	in.TenantID = tid
	in.Template = "" // only PUT /rules/templates/{key} makes template rules
	if err := alerting.Validate(in); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.pollerRuleOK(w, r, in, nil) {
		return
	}
	out, err := s.Store.Rules.Create(r.Context(), p.Scope, in)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.rulesChanged(tid)
	s.audit(r, tid, "rule.create", target("rule", out.ID, out.Name))
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) updateRule(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	cur, err := s.Store.Rules.Get(r.Context(), p.Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if !auth.CanWrite(p, cur.TenantID) {
		forbidden(w)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		fail(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	var keys map[string]json.RawMessage
	if json.Unmarshal(body, &keys) != nil {
		fail(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	in := cur
	if _, ok := keys["params"]; ok {
		// params is replaced whole: a key the client left out (such as the
		// text value of a rule switched to a number) must not survive.
		in.Params = store.RuleParams{}
	}
	if json.Unmarshal(body, &in) != nil {
		fail(w, http.StatusBadRequest, "JSON tidak valid")
		return
	}
	in.ID, in.TenantID = cur.ID, cur.TenantID
	if err := alerting.Validate(in); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.pollerRuleOK(w, r, in, &cur) {
		return
	}
	out, err := s.Store.Rules.Update(r.Context(), p.Scope, in)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.rulesChanged(cur.TenantID)
	s.audit(r, cur.TenantID, "rule.update", target("rule", out.ID, out.Name))
	writeJSON(w, http.StatusOK, out)
}

// pollerRuleOK checks the poller and field of a poller_value rule when it
// is created or when an update changes them; an unchanged rule whose
// poller stopped running stays editable. It answers 400 and returns false
// when the check fails.
func (s *Server) pollerRuleOK(w http.ResponseWriter, r *http.Request, in store.Rule, cur *store.Rule) bool {
	if in.Kind != "poller_value" {
		return true
	}
	if cur != nil && cur.Kind == in.Kind && cur.Params.Poller == in.Params.Poller && cur.Params.Field == in.Params.Field {
		return true
	}
	if err := s.checkPollerRule(r.Context(), in.TenantID, in.Params); err != nil {
		if errors.Is(err, errPollerRuleField) {
			fail(w, http.StatusBadRequest, err.Error())
		} else {
			s.storeFail(w, err)
		}
		return false
	}
	return true
}

func (s *Server) deleteRule(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	cur, err := s.Store.Rules.Get(r.Context(), p.Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if !auth.CanWrite(p, cur.TenantID) {
		forbidden(w)
		return
	}
	if err := s.Store.Rules.Delete(r.Context(), p.Scope, id); err != nil {
		s.storeFail(w, err)
		return
	}
	s.rulesChanged(cur.TenantID)
	s.audit(r, cur.TenantID, "rule.delete", target("rule", cur.ID, cur.Name))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- notification channels ----

func (s *Server) listChannels(w http.ResponseWriter, r *http.Request) {
	cs, err := s.Store.Channels.List(r.Context(), viewScope(r))
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(cs))
}

type channelReq struct {
	TenantID int64           `json:"tenant_id"`
	Kind     string          `json:"kind"`
	Name     string          `json:"name"`
	Config   json.RawMessage `json:"config"`
	Enabled  *bool           `json:"enabled"`
}

func (s *Server) createChannel(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	var in channelReq
	if !decode(w, r, &in) {
		return
	}
	tid, ok := tenantFor(w, p, in.TenantID)
	if !ok {
		return
	}
	if !auth.CanWrite(p, tid) {
		forbidden(w)
		return
	}
	if _, err := notify.Build(in.Kind, in.Config); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	enabled := in.Enabled == nil || *in.Enabled
	out, err := s.Store.Channels.Create(r.Context(), p.Scope, store.Channel{TenantID: tid, Kind: in.Kind, Name: in.Name, Config: in.Config, Enabled: enabled})
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, tid, "channel.create", target("channel", out.ID, out.Name))
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) channel(w http.ResponseWriter, r *http.Request) (store.Channel, bool) {
	p := principal(r)
	id, ok := idParam(w, r)
	if !ok {
		return store.Channel{}, false
	}
	c, err := s.Store.Channels.Get(r.Context(), p.Scope, id)
	if err != nil {
		s.storeFail(w, err)
		return store.Channel{}, false
	}
	if !auth.CanWrite(p, c.TenantID) {
		forbidden(w)
		return store.Channel{}, false
	}
	return c, true
}

func (s *Server) updateChannel(w http.ResponseWriter, r *http.Request) {
	cur, ok := s.channel(w, r)
	if !ok {
		return
	}
	in := channelReq{Name: cur.Name, Enabled: &cur.Enabled}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Config) > 0 && string(in.Config) != "null" {
		if _, err := notify.Build(cur.Kind, in.Config); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		in.Config = nil
	}
	upd := store.Channel{ID: cur.ID, Name: in.Name, Config: in.Config, Enabled: in.Enabled == nil || *in.Enabled}
	out, err := s.Store.Channels.Update(r.Context(), principal(r).Scope, upd)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, cur.TenantID, "channel.update", target("channel", out.ID, out.Name))
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteChannel(w http.ResponseWriter, r *http.Request) {
	cur, ok := s.channel(w, r)
	if !ok {
		return
	}
	if err := s.Store.Channels.Delete(r.Context(), principal(r).Scope, cur.ID); err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, cur.TenantID, "channel.delete", target("channel", cur.ID, cur.Name))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) testChannel(w http.ResponseWriter, r *http.Request) {
	cur, ok := s.channel(w, r)
	if !ok {
		return
	}
	full, err := s.Store.Channels.Reveal(r.Context(), cur.ID)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	ch, err := notify.Build(full.Kind, full.Config)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	t, _ := s.Store.Tenants.Get(r.Context(), store.Scope{All: true}, cur.TenantID)
	now := time.Now()
	m := notify.Message{Title: "🔔 Tes notifikasi GNC NMS", Severity: "info", Kind: "test", Tenant: t.Name, At: now,
		Body: "Kanal \"" + cur.Name + "\" berfungsi.\nPelanggan: " + t.Name + "\nWaktu: " + now.In(time.FixedZone("WIB", 7*3600)).Format("15:04 WIB, 02 Jan 2006")}
	errs := notify.Dispatch(context.WithoutCancel(r.Context()), []notify.Channel{ch}, m)
	if errs[0] != nil {
		fail(w, http.StatusBadGateway, errs[0].Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---- discovery ----

func (s *Server) listDiscovery(w http.ResponseWriter, r *http.Request) {
	js, err := s.Store.Discovery.List(r.Context(), viewScope(r), 50)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(js))
}

func (s *Server) createDiscovery(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	var in store.DiscoveryJob
	if !decode(w, r, &in) {
		return
	}
	tid, ok := tenantFor(w, p, in.TenantID)
	if !ok {
		return
	}
	if !auth.CanWrite(p, tid) {
		forbidden(w)
		return
	}
	if _, err := discovery.ParseCIDR(in.CIDR); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(in.CredentialIDs) == 0 {
		fail(w, http.StatusBadRequest, "pilih minimal satu kredensial SNMP")
		return
	}
	job, err := s.Store.Discovery.Create(r.Context(), p.Scope, store.DiscoveryJob{TenantID: tid, CIDR: in.CIDR, CredentialIDs: in.CredentialIDs})
	if errors.Is(err, store.ErrInvalid) {
		fail(w, http.StatusBadRequest, "kredensial tidak ditemukan untuk pelanggan ini")
		return
	}
	if err != nil {
		s.storeFail(w, err)
		return
	}
	s.audit(r, tid, "discovery.create", target("discovery", job.ID, job.CIDR))
	if s.Discover != nil {
		s.Discover(job)
	}
	writeJSON(w, http.StatusAccepted, job)
}
