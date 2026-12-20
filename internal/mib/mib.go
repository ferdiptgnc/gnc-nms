// Package mib resolves OID names from the bundled IETF MIB modules plus MIB
// files uploaded by GNC staff. MIB files are parsed only, never executed.
package mib

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing/fstest"

	"github.com/sleepinggenius2/gosmi"
	"github.com/sleepinggenius2/gosmi/parser"
)

//go:embed std/*.txt
var stdFS embed.FS

// stdModules lists the bundled modules in load order; earlier modules win
// when two modules name the same OID (IF-MIB::ifDescr over RFC1213-MIB::ifDescr).
var stdModules = []string{
	"SNMPv2-SMI", "SNMPv2-TC", "SNMPv2-CONF", "SNMPv2-MIB", "IANAifType-MIB", "IF-MIB",
	"SNMP-FRAMEWORK-MIB", "UUID-TC-MIB", "IANA-ENTITY-MIB", "ENTITY-MIB", "ENTITY-SENSOR-MIB",
	"HOST-RESOURCES-MIB", "HOST-RESOURCES-TYPES", "POWER-ETHERNET-MIB", "BRIDGE-MIB", "P-BRIDGE-MIB",
	"Q-BRIDGE-MIB", "RMON-MIB", "RMON2-MIB", "TOKEN-RING-RMON-MIB",
	"RFC1155-SMI", "RFC-1212", "RFC-1215", "RFC1213-MIB", "RFC1271-MIB",
}

var (
	moduleRe  = regexp.MustCompile(`(?m)^\s*([A-Za-z][A-Za-z0-9-]*)\s+DEFINITIONS\s*::=\s*BEGIN`)
	commentRe = regexp.MustCompile(`--[^\n]*`)
	numericRe = regexp.MustCompile(`^\.?\d+(\.\d+)*$`)
	suffixRe  = regexp.MustCompile(`^(\.\d+)+$`)
	buildMu   sync.Mutex // gosmi keeps global state
)

// ModuleName returns the module name declared in a MIB source.
func ModuleName(src string) (string, error) {
	m := moduleRe.FindStringSubmatch(commentRe.ReplaceAllString(src, ""))
	if m == nil {
		return "", errors.New("bukan file MIB: baris \"NAMA-MIB DEFINITIONS ::= BEGIN\" tidak ditemukan")
	}
	return m[1], nil
}

// Index maps numeric OIDs to qualified names and back.
type Index struct {
	byOID  map[string]string // ".1.3.6.1.2.1.2.2.1.2" → "IF-MIB::ifDescr"
	byName map[string]string // "ifDescr" and "IF-MIB::ifDescr" → numeric
}

// Build loads the bundled modules and the user modules (module name →
// source). A user module that fails to parse or load is skipped and its error
// returned under its module name; the rest of the index still works.
func Build(user map[string]string) (*Index, map[string]error) {
	buildMu.Lock()
	defer buildMu.Unlock()
	errs := map[string]error{}
	files := fstest.MapFS{}
	std := map[string]bool{}
	for _, name := range stdModules {
		b, err := fs.ReadFile(stdFS, "std/"+name+".txt")
		if err != nil {
			errs[name] = err
			continue
		}
		files[name+".txt"] = &fstest.MapFile{Data: b}
		std[name] = true
	}
	var userOrder []string
	for name, src := range user {
		if std[name] {
			errs[name] = fmt.Errorf("modul %s sudah dibundel", name)
			continue
		}
		if _, err := parser.Parse(strings.NewReader(src)); err != nil {
			errs[name] = err
			continue
		}
		files[name+".txt"] = &fstest.MapFile{Data: []byte(src)}
		userOrder = append(userOrder, name)
	}

	gosmi.Init()
	defer gosmi.Exit()
	gosmi.SetFS(gosmi.NamedFS("gnc", files))
	rank := map[string]int{}
	load := func(name string, r int) {
		if _, err := gosmi.LoadModule(name); err != nil {
			errs[name] = err
			return
		}
		if _, ok := rank[name]; !ok {
			rank[name] = r
		}
	}
	for i, name := range stdModules {
		if std[name] && !strings.HasPrefix(name, "RFC") {
			load(name, i)
		}
	}
	for i, name := range userOrder {
		load(name, 1000+i)
	}
	for i, name := range stdModules { // SMIv1 modules last: lowest priority
		if std[name] && strings.HasPrefix(name, "RFC") {
			load(name, 2000+i)
		}
	}

	x := &Index{byOID: map[string]string{}, byName: map[string]string{}}
	best := map[string]int{} // key → rank of the module that set it
	set := func(m map[string]string, k, v string, r int) {
		if old, ok := best[k]; ok && old <= r {
			return
		}
		m[k], best[k] = v, r
	}
	for _, mod := range gosmi.GetLoadedModules() {
		r, ok := rank[mod.Name]
		if !ok {
			r = 3000 // pulled in as an import only
		}
		for _, n := range mod.GetNodes() {
			if n.Name == "" {
				continue
			}
			oid := "." + strings.Trim(n.RenderNumeric(), ".")
			qualified := mod.Name + "::" + n.Name
			set(x.byOID, "oid:"+oid, qualified, r)
			set(x.byName, "name:"+n.Name, oid, r)
			x.byName["name:"+qualified] = oid
		}
	}
	// strip the namespacing used to share one rank table
	clean := func(m map[string]string, prefix string) map[string]string {
		out := make(map[string]string, len(m))
		for k, v := range m {
			out[strings.TrimPrefix(k, prefix)] = v
		}
		return out
	}
	x.byOID, x.byName = clean(x.byOID, "oid:"), clean(x.byName, "name:")
	if len(errs) == 0 {
		errs = nil
	}
	return x, errs
}

// Name returns the qualified name of the longest known prefix of oid plus the
// remaining instance suffix ("IF-MIB::ifDescr.3").
func (x *Index) Name(oid string) (string, bool) {
	if x == nil || !numericRe.MatchString(oid) {
		return "", false
	}
	p := "." + strings.Trim(oid, ".")
	suffix := ""
	for p != "" {
		if name, ok := x.byOID[p]; ok {
			return name + suffix, true
		}
		i := strings.LastIndexByte(p, '.')
		suffix = p[i:] + suffix
		p = p[:i]
	}
	return "", false
}

// OID resolves "ifDescr", "IF-MIB::ifDescr" or "IF-MIB::ifDescr.3" to a
// numeric OID; a numeric input is returned normalized.
func (x *Index) OID(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if numericRe.MatchString(name) {
		return "." + strings.Trim(name, "."), true
	}
	if x == nil {
		return "", false
	}
	mod, obj, qualified := strings.Cut(name, "::")
	if !qualified {
		obj, mod = mod, ""
	}
	suffix := ""
	if i := strings.IndexByte(obj, '.'); i >= 0 {
		obj, suffix = obj[:i], obj[i:]
		if !suffixRe.MatchString(suffix) {
			return "", false
		}
	}
	key := obj
	if qualified {
		key = mod + "::" + obj
	}
	oid, ok := x.byName[key]
	if !ok {
		return "", false
	}
	return oid + suffix, true
}

// Holder shares the current index between requests and swaps it atomically
// after an upload or delete.
type Holder struct{ p atomic.Pointer[Index] }

// Get returns the current index, building the bundled one on first use.
func (h *Holder) Get() *Index {
	if x := h.p.Load(); x != nil {
		return x
	}
	x, _ := Build(nil)
	h.p.CompareAndSwap(nil, x)
	return h.p.Load()
}

// Set replaces the index with one already built (after a trial Build).
func (h *Holder) Set(x *Index) { h.p.Store(x) }

// Rebuild replaces the index with one built from the bundled and user modules.
func (h *Holder) Rebuild(user map[string]string) map[string]error {
	x, errs := Build(user)
	h.p.Store(x)
	return errs
}
