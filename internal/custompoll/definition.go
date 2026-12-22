package custompoll

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gncnms/internal/store"
)

// Field types.
const (
	TypeGauge     = "gauge"
	TypeCounter   = "counter"
	TypeText      = "text"
	TypeEnum      = "enum"
	TypeIP        = "ip"
	TypeMAC       = "mac"
	TypeTimeticks = "timeticks"
	TypeSeconds   = "seconds"
)

// Limits shared with the API and UI.
const (
	MinInterval     = 60
	MaxInterval     = 86400
	DefaultMaxRows  = 2000
	MaxRowsLimit    = 5000
	maxRelativeSubs = 3
)

var (
	keyRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
	fieldRe    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	absOIDRe   = regexp.MustCompile(`^\.?\d+(\.\d+)+$`)
	relOIDRe   = regexp.MustCompile(`^\.\d+(\.\d+)*$`)
	fieldTypes = []string{TypeGauge, TypeCounter, TypeText, TypeEnum, TypeIP, TypeMAC, TypeTimeticks, TypeSeconds}
	feeds      = []string{"hotspot", "wireless", "capsman"}
)

// KeyValid reports whether s is a valid poller key.
func KeyValid(s string) bool { return keyRe.MatchString(s) }

// FieldNameValid reports whether s is a valid field name.
func FieldNameValid(s string) bool { return fieldRe.MatchString(s) }

// Errors maps a JSON path of the poller ("definition.fields[2].formula") to
// an Indonesian message shown next to that input.
type Errors map[string]string

func (e Errors) Error() string {
	keys := make([]string, 0, len(e))
	for k := range e {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+e[k])
	}
	return strings.Join(parts, "; ")
}

// Defaults fills the interval and row limit when they are unset.
func Defaults(p *store.Poller) {
	if p.IntervalSeconds == 0 {
		if p.Kind == "table" {
			p.IntervalSeconds = 300
		} else {
			p.IntervalSeconds = 60
		}
	}
	if p.Kind == "table" && p.Definition.MaxRows == 0 {
		p.Definition.MaxRows = DefaultMaxRows
	}
}

// Validate checks a poller and returns nil when it is valid.
func Validate(p store.Poller) Errors {
	errs := Errors{}
	if strings.TrimSpace(p.Name) == "" {
		errs["name"] = "nama wajib diisi"
	}
	if !keyRe.MatchString(p.Key) {
		errs["key"] = "key hanya huruf kecil, angka, titik, garis bawah, atau tanda minus (maksimal 64)"
	}
	table := p.Kind == "table"
	if p.Kind != "scalar" && !table {
		errs["kind"] = "pilih scalar atau tabel"
	}
	if p.IntervalSeconds < MinInterval || p.IntervalSeconds > MaxInterval {
		errs["interval_seconds"] = fmt.Sprintf("interval %d sampai %d detik", MinInterval, MaxInterval)
	}
	if p.Kind == "scalar" || table { // the definition's shape depends on the kind
		validateDefinition(p.Definition, table, errs)
	}
	for _, m := range p.Scope.Models {
		if _, err := path.Match(m, ""); err != nil || strings.TrimSpace(m) == "" {
			errs["scope.models"] = fmt.Sprintf("pola model %q tidak valid", m)
			break
		}
	}
	for _, o := range p.Scope.OS {
		if strings.TrimSpace(o) == "" {
			errs["scope.os"] = "OS tidak boleh kosong"
			break
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

func validateDefinition(d store.PollerDefinition, table bool, errs Errors) {
	if table {
		if !absOIDRe.MatchString(d.Table) {
			errs["definition.table"] = "OID entry tabel wajib diisi dalam bentuk angka, mis. .1.3.6.1.2.1.2.2.1"
		}
	} else if d.Table != "" {
		errs["definition.table"] = "poller scalar tidak memakai OID tabel"
	}
	if len(d.Fields) == 0 {
		errs["definition.fields"] = "tambahkan minimal satu field"
	}
	byName := map[string]store.PollerField{}
	inputs := map[string]bool{} // fields a formula may read
	for _, f := range d.Fields {
		if f.Formula == "" && f.Type == TypeGauge {
			inputs[f.Name] = true
		}
	}
	for i, f := range d.Fields {
		at := fmt.Sprintf("definition.fields[%d]", i)
		switch {
		case !fieldRe.MatchString(f.Name):
			errs[at+".name"] = "nama field: huruf kecil, angka, garis bawah, diawali huruf (maksimal 32)"
		case byName[f.Name].Name != "":
			errs[at+".name"] = fmt.Sprintf("nama field %q sudah dipakai", f.Name)
		default:
			byName[f.Name] = f
		}
		if !slices.Contains(fieldTypes, f.Type) {
			errs[at+".type"] = "tipe tidak dikenal"
		}
		if f.Type == TypeEnum && len(f.Enum) == 0 {
			errs[at+".enum"] = "isi daftar nilai enum, mis. 1 = sinkron"
		}
		if f.Index != "" {
			validateIndexField(f, table, errs, at+".index")
			continue
		}
		if f.Formula != "" {
			if f.OID != "" {
				errs[at+".oid"] = "field rumus tidak memakai OID"
			}
			if f.Type != TypeGauge {
				errs[at+".type"] = "field rumus harus bertipe gauge"
			}
			if _, err := ParseFormula(f.Formula, inputs); err != nil {
				errs[at+".formula"] = err.Error()
			}
			continue
		}
		switch {
		case f.OID == "":
			errs[at+".oid"] = "OID wajib diisi"
		case table && (!relOIDRe.MatchString(f.OID) || strings.Count(f.OID, ".") > maxRelativeSubs):
			errs[at+".oid"] = "OID kolom relatif terhadap entry tabel, mis. .2"
		case !table && !absOIDRe.MatchString(f.OID):
			errs[at+".oid"] = "OID lengkap dalam bentuk angka, mis. .1.3.6.1.2.1.1.3.0"
		}
	}
	if table && len(d.Fields) > 0 && !slices.ContainsFunc(d.Fields, func(f store.PollerField) bool {
		return f.OID != "" && f.Formula == "" && f.Index == ""
	}) {
		errs["definition.fields"] = "tabel perlu minimal satu kolom OID"
	}
	if d.Label != "" {
		if !table {
			errs["definition.label"] = "label baris hanya untuk tabel"
		} else if f, ok := byName[d.Label]; !ok {
			errs["definition.label"] = fmt.Sprintf("field label %q tidak ada", d.Label)
		} else if f.Hidden {
			errs["definition.label"] = "field label tampil ke pelanggan, jadi tidak boleh disembunyikan"
		}
	}
	for _, g := range d.Graph {
		f, ok := byName[g]
		if !ok {
			errs["definition.graph"] = fmt.Sprintf("field grafik %q tidak ada", g)
			break
		}
		if f.Type != TypeGauge && f.Type != TypeCounter {
			errs["definition.graph"] = fmt.Sprintf("field %q bukan angka gauge atau counter", g)
			break
		}
		if f.Hidden {
			errs["definition.graph"] = fmt.Sprintf("field %q disembunyikan dari pelanggan, jadi tidak bisa digrafikkan", g)
			break
		}
	}
	if d.Count && !table {
		errs["definition.count"] = "jumlah baris hanya untuk tabel"
	}
	if table && (d.MaxRows < 1 || d.MaxRows > MaxRowsLimit) {
		errs["definition.max_rows"] = fmt.Sprintf("batas baris 1 sampai %d", MaxRowsLimit)
	}
	if d.FeedsClients != "" && (!table || !slices.Contains(feeds, d.FeedsClients)) {
		errs["definition.feeds_clients"] = "sumber klien: hotspot, wireless, atau capsman (khusus tabel)"
	}
}

// indexTypes are the field types an index field may have.
var indexTypes = []string{TypeGauge, TypeText, TypeMAC, TypeIP}

// validateIndexField checks a field that reads the row index.
func validateIndexField(f store.PollerField, table bool, errs Errors, at string) {
	a, b, ok := indexRange(f.Index)
	switch {
	case !table:
		errs[at] = "indeks baris hanya untuk tabel"
	case f.OID != "" || f.Formula != "":
		errs[at] = "field indeks tidak memakai OID atau rumus"
	case !ok:
		errs[at] = fmt.Sprintf("indeks berupa angka atau rentang, mis. 7 atau 1-6 (1 sampai %d)", maxIndexSub)
	case !slices.Contains(indexTypes, f.Type):
		errs[at] = "field indeks bertipe gauge, text, mac, atau ip"
	case indexWidth(f.Type) != 0 && b-a+1 != indexWidth(f.Type):
		errs[at] = fmt.Sprintf("tipe %s butuh tepat %d bagian indeks", f.Type, indexWidth(f.Type))
	}
}
