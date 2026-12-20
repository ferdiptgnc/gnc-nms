package api

import (
	"errors"
	"net/http"
	"strings"

	"gncnms/internal/mib"
	"gncnms/internal/store"
)

// maxMIBSource is the largest MIB file accepted (spec 8.3).
const maxMIBSource = 2 << 20

func (s *Server) mibIndex() *mib.Index {
	if s.MIB == nil {
		return nil
	}
	return s.MIB.Get()
}

func (s *Server) listMibs(w http.ResponseWriter, r *http.Request) {
	if !isStaff(principal(r)) {
		forbidden(w)
		return
	}
	ms, err := s.Store.Mibs.List(r.Context())
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(ms))
}

// uploadMib stores a module only after the index builds it without error,
// then swaps the shared index.
func (s *Server) uploadMib(w http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if !isPlatformAdmin(p) {
		forbidden(w)
		return
	}
	var in struct {
		Filename string `json:"filename"`
		Source   string `json:"source"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Source) > maxMIBSource {
		fail(w, http.StatusRequestEntityTooLarge, "file MIB maksimal 2 MB")
		return
	}
	module, err := mib.ModuleName(in.Source)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	in.Filename = strings.TrimSpace(in.Filename)
	if in.Filename == "" {
		in.Filename = module + ".mib"
	}
	s.mibMu.Lock()
	defer s.mibMu.Unlock()
	ctx := r.Context()
	sources, err := s.Store.Mibs.Sources(ctx)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if _, dup := sources[module]; dup {
		fail(w, http.StatusConflict, "modul "+module+" sudah diunggah; hapus dulu untuk menggantinya")
		return
	}
	sources[module] = in.Source
	x, errs := mib.Build(sources)
	if err := errs[module]; err != nil {
		fail(w, http.StatusBadRequest, "MIB "+module+" tidak bisa dibaca: "+err.Error())
		return
	}
	out, err := s.Store.Mibs.Add(ctx, store.Mib{Module: module, Filename: in.Filename, Source: in.Source, UploadedBy: &p.User.ID})
	if errors.Is(err, store.ErrConflict) {
		fail(w, http.StatusConflict, "modul "+module+" sudah diunggah; hapus dulu untuk menggantinya")
		return
	} else if err != nil {
		s.storeFail(w, err)
		return
	}
	s.holder().Set(x)
	s.audit(r, 0, "mib.upload", target("mib", out.ID, out.Module))
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) holder() *mib.Holder {
	if s.MIB == nil {
		return &mib.Holder{}
	}
	return s.MIB
}

func (s *Server) deleteMib(w http.ResponseWriter, r *http.Request) {
	if !isPlatformAdmin(principal(r)) {
		forbidden(w)
		return
	}
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	s.mibMu.Lock()
	defer s.mibMu.Unlock()
	ctx := r.Context()
	ms, err := s.Store.Mibs.List(ctx)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	var cur *store.Mib
	for i := range ms {
		if ms[i].ID == id {
			cur = &ms[i]
		}
	}
	if cur == nil {
		s.storeFail(w, store.ErrNotFound)
		return
	}
	if err := s.Store.Mibs.Delete(ctx, id); err != nil {
		s.storeFail(w, err)
		return
	}
	sources, err := s.Store.Mibs.Sources(ctx)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	if errs := s.holder().Rebuild(sources); len(errs) > 0 {
		s.log().Warn("mib: rebuild after delete", "errors", errs)
	}
	s.audit(r, 0, "mib.delete", target("mib", cur.ID, cur.Module))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// resolveMib maps a MIB name ("ifDescr", "IF-MIB::ifDescr.3") or a numeric
// OID to {oid, name}.
func (s *Server) resolveMib(w http.ResponseWriter, r *http.Request) {
	if !isStaff(principal(r)) {
		forbidden(w)
		return
	}
	idx := s.mibIndex()
	oid, ok := idx.OID(r.URL.Query().Get("q"))
	if !ok {
		fail(w, http.StatusNotFound, "nama MIB tidak dikenal")
		return
	}
	name, _ := idx.Name(oid)
	writeJSON(w, http.StatusOK, map[string]string{"oid": oid, "name": name})
}
