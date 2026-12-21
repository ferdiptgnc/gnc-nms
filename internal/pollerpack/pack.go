// Package pollerpack holds the builtin poller packs: vendor pollers GNC ships
// in the binary, each with ready-made alert rules a tenant can switch on.
package pollerpack

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"regexp"
	"slices"
	"sort"

	"gopkg.in/yaml.v3"

	"gncnms/internal/alerting"
	"gncnms/internal/custompoll"
	"gncnms/internal/store"
)

//go:embed packs/*.yaml
var packsFS embed.FS

// Entry is one builtin poller in a pack file.
type Entry struct {
	Key        string                 `json:"key"`
	Name       string                 `json:"name"`
	Version    int                    `json:"version"`
	Kind       string                 `json:"kind"`
	Interval   int                    `json:"interval"`
	Enabled    *bool                  `json:"enabled"` // nil means true
	Scope      store.PollerScope      `json:"scope"`
	Definition store.PollerDefinition `json:"definition"`
	Alerts     []Alert                `json:"alerts"`
}

// Alert is a ready-made poller_value rule shipped with an entry.
type Alert struct {
	Key        string  `json:"key"`
	Name       string  `json:"name"`
	Field      string  `json:"field"`
	Op         string  `json:"op"`
	Value      string  `json:"value"`
	Threshold  float64 `json:"threshold"`
	Severity   string  `json:"severity"`
	ForSeconds int     `json:"for_seconds"`
}

// Template is an alert as a tenant sees it: a rule they can switch on.
type Template struct {
	Key        string // "<poller key>.<alert key>"
	Name       string
	Poller     string
	PollerName string
	Severity   string
	Params     store.RuleParams
}

var (
	mibRe      = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*::[a-z][A-Za-z0-9]*$`)
	alertKeyRe = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	severities = []string{"info", "warning", "critical"}
)

// Load reads the packs embedded in the binary.
func Load() ([]Entry, error) {
	sub, err := fs.Sub(packsFS, "packs")
	if err != nil {
		return nil, err
	}
	return LoadFS(sub)
}

// LoadFS reads and validates every *.yaml file at the root of fsys, in name
// order. Keys must be unique across files.
func LoadFS(fsys fs.FS) ([]Entry, error) {
	names, err := fs.Glob(fsys, "*.yaml")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var out []Entry
	seen := map[string]string{}
	for _, name := range names {
		raw, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		entries, err := decode(name, raw)
		if err != nil {
			return nil, err
		}
		for i, e := range entries {
			if prev, dup := seen[e.Key]; dup {
				return nil, fmt.Errorf("%s: %s: key already used in %s", name, e.Key, prev)
			}
			seen[e.Key] = name
			if err := check(e); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", name, entryName(e, i), err)
			}
		}
		out = append(out, entries...)
	}
	return out, nil
}

// decode turns one YAML list into entries, refusing unknown fields. YAML map
// keys become strings first, so enum maps may use integer keys.
func decode(name string, raw []byte) ([]Entry, error) {
	var doc any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	list, ok := doc.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: a pack file is a list of pollers", name)
	}
	out := make([]Entry, 0, len(list))
	for i, item := range list {
		key := fmt.Sprintf("entry %d", i+1)
		if m, ok := item.(map[string]any); ok {
			if k, ok := m["key"].(string); ok && k != "" {
				key = k
			}
		}
		js, err := json.Marshal(stringKeys(item))
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", name, key, err)
		}
		dec := json.NewDecoder(bytes.NewReader(js))
		dec.DisallowUnknownFields()
		var e Entry
		if err := dec.Decode(&e); err != nil {
			var te *json.UnmarshalTypeError
			if errors.As(err, &te) && te.Type.Kind() == reflect.String {
				err = fmt.Errorf("%w (quote the value, e.g. oid: \".2\")", err)
			}
			return nil, fmt.Errorf("%s: %s: %w", name, key, err)
		}
		out = append(out, e)
	}
	return out, nil
}

// stringKeys converts every YAML map key to a string, recursively.
func stringKeys(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = stringKeys(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = stringKeys(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = stringKeys(val)
		}
		return out
	}
	return v
}

func entryName(e Entry, i int) string {
	if e.Key != "" {
		return e.Key
	}
	return fmt.Sprintf("entry %d", i+1)
}

// Poller is the entry as a builtin poller row.
func (e Entry) Poller() store.Poller {
	p := store.Poller{
		Key: e.Key, Name: e.Name, Kind: e.Kind, Definition: e.Definition, Scope: e.Scope,
		IntervalSeconds: e.Interval, Enabled: e.Enabled == nil || *e.Enabled,
		Builtin: true, PackVersion: e.Version,
	}
	custompoll.Defaults(&p)
	return p
}

// check validates one entry: its poller, MIB names and alerts.
func check(e Entry) error {
	if e.Version < 1 {
		return errors.New("version must be 1 or more")
	}
	p := e.Poller()
	if errs := custompoll.Validate(p); errs != nil {
		return errs
	}
	fields := map[string]store.PollerField{}
	for _, f := range p.Definition.Fields {
		fields[f.Name] = f
		if f.OID != "" && !mibRe.MatchString(f.MIB) {
			return fmt.Errorf("field %s: mib must be MODULE::object, got %q", f.Name, f.MIB)
		}
	}
	keys := map[string]bool{}
	for _, a := range e.Alerts {
		if !alertKeyRe.MatchString(a.Key) || keys[a.Key] {
			return fmt.Errorf("alert %q: key must be unique, lowercase letters, digits or underscores", a.Key)
		}
		keys[a.Key] = true
		if err := checkAlert(p, fields, a); err != nil {
			return fmt.Errorf("alert %s: %w", a.Key, err)
		}
	}
	return nil
}

func checkAlert(p store.Poller, fields map[string]store.PollerField, a Alert) error {
	f, ok := fields[a.Field]
	switch {
	case !ok:
		return fmt.Errorf("field %q does not exist", a.Field)
	case f.Hidden:
		return fmt.Errorf("field %q is hidden from customers", a.Field)
	case f.Type != custompoll.TypeEnum && !slices.Contains(p.Definition.Graph, f.Name):
		return fmt.Errorf("field %q is neither graphed nor an enum", a.Field)
	case !slices.Contains(severities, a.Severity):
		return fmt.Errorf("severity %q is not info, warning or critical", a.Severity)
	}
	if f.Type == custompoll.TypeEnum {
		if a.Op != "==" && a.Op != "!=" {
			return fmt.Errorf("enum field %q compares with == or != only", a.Field)
		}
		if !enumHas(f.Enum, a.Value) {
			return fmt.Errorf("value %q is not one of the labels of %q", a.Value, a.Field)
		}
	}
	return alerting.Validate(store.Rule{Name: a.Name, Kind: alerting.KindPollerValue, Severity: a.Severity,
		Params: params(p.Key, a)})
}

func enumHas(m map[string]string, label string) bool {
	for _, l := range m {
		if l == label {
			return true
		}
	}
	return false
}

func params(poller string, a Alert) store.RuleParams {
	return store.RuleParams{Poller: poller, Field: a.Field, Op: a.Op, Value: a.Value, Threshold: a.Threshold,
		ForSeconds: a.ForSeconds}
}

// Templates lists every entry's alerts as templates, in entry then alert order.
func Templates(entries []Entry) []Template {
	var out []Template
	for _, e := range entries {
		for _, a := range e.Alerts {
			out = append(out, Template{Key: e.Key + "." + a.Key, Name: a.Name, Poller: e.Key,
				PollerName: e.Name, Severity: a.Severity, Params: params(e.Key, a)})
		}
	}
	return out
}
