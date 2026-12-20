package custompoll

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	"gncnms/internal/metrics"
	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// Series caps (spec 7.3).
const (
	MaxGraphRows  = 200 // rows per (device, poller) that become series per field
	maxLabelRunes = 64
)

// Metric names.
const (
	MetricValue   = "gnc_poller_value"
	MetricCounter = "gnc_poller_counter"
	MetricRows    = "gnc_poller_rows"
)

// Budget is the number of series a device may still produce this run.
type Budget struct{ left int }

// NewBudget returns a budget of n series.
func NewBudget(n int) *Budget { return &Budget{left: n} }

func (b *Budget) take() bool {
	if b.left <= 0 {
		return false
	}
	b.left--
	return true
}

// Samples turns a run into VictoriaMetrics samples. Only graph fields and the
// row count become series; at most MaxGraphRows rows per field and no more
// than the budget allows. limited reports that a cap dropped series.
func Samples(d store.Device, p store.Poller, r RunResult, at time.Time, b *Budget) (out []metrics.Sample, limited bool) {
	if r.Err != nil {
		return nil, false
	}
	base := func() map[string]string {
		return map[string]string{
			"tenant": strconv.FormatInt(d.TenantID, 10),
			"device": strconv.FormatInt(d.ID, 10),
			"poller": p.Key,
		}
	}
	table := p.Kind == "table"
	if table && p.Definition.Count {
		if b.take() {
			out = append(out, metrics.Sample{Name: MetricRows, Labels: base(), Value: float64(len(r.Rows)), TS: at})
		} else {
			limited = true
		}
	}
	types := map[string]string{}
	for _, f := range p.Definition.Fields {
		types[f.Name] = f.Type
	}
	rows := r.Rows
	if len(rows) > MaxGraphRows && len(p.Definition.Graph) > 0 {
		rows, limited = rows[:MaxGraphRows], true
	}
	for _, field := range p.Definition.Graph {
		name := MetricValue
		if types[field] == TypeCounter {
			name = MetricCounter
		}
		for _, row := range rows {
			v, ok := row.Values[field].(float64)
			if !ok {
				continue
			}
			if !b.take() {
				limited = true
				continue
			}
			l := base()
			l["field"] = field
			l["row"] = row.Index
			if !table {
				l["row"] = "0"
			} else if text := RowLabel(p, row); text != "" {
				l["label"] = text
			}
			out = append(out, metrics.Sample{Name: name, Labels: l, Value: v, TS: at})
		}
	}
	return out, limited
}

// RowLabel is a table row's display label: the value of the definition's
// label field, cleaned as for the label series label. "" for scalars, tables
// without a label field and empty values.
func RowLabel(p store.Poller, row Row) string {
	if p.Kind != "table" || p.Definition.Label == "" {
		return ""
	}
	return labelText(row.Values[p.Definition.Label])
}

// labelText renders a row label value as valid UTF-8 without control
// characters, at most 64 runes. Escaping for the wire is metrics.VM's job.
func labelText(v any) string {
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return ""
	}
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, snmpx.Sanitize([]byte(s)))
	s = strings.TrimSpace(s)
	if rs := []rune(s); len(rs) > maxLabelRunes {
		s = strings.TrimSpace(string(rs[:maxLabelRunes]))
	}
	return s
}
