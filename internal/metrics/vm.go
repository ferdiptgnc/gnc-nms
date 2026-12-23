// Package metrics writes and reads time series in VictoriaMetrics.
//
// Clients never send PromQL: BuildPromQL turns a typed Query into expressions
// that always carry the tenant and device label filters. The exceptions are
// BuildSparklineQuery, which filters on device ids the caller has checked, and
// QueryRange, whose expression comes from the server (the forecast job).
package metrics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Sample is one data point.
type Sample struct {
	Name   string
	Labels map[string]string
	Value  float64
	TS     time.Time
}

// Query asks for one chart's worth of data.
type Query struct {
	TenantID, DeviceID int64
	Kind               string
	IfIndex            int
	// Poller and Field select a custom poller series (kinds poller,
	// poller_counter and poller_rows; poller_rows needs no field).
	Poller, Field string
	Start, End    time.Time
	Step          time.Duration
}

// Series is one line on a chart. Points are [unix seconds, value].
type Series struct {
	Label  string       `json:"label"`
	Points [][2]float64 `json:"points"`
}

// Expr is one PromQL expression with the label its series get.
type Expr struct {
	Label  string
	PromQL string
}

// Kinds lists the chart kinds the API accepts.
var Kinds = []string{"traffic", "errors", "discards", "cpu", "memory", "temperature", "voltage", "sessions", "rtt", "loss", "poll", "poller", "poller_counter", "poller_rows"}

// VM is a VictoriaMetrics single-node client.
type VM struct {
	base string
	hc   *http.Client
}

// NewVM returns a client for baseURL (e.g. http://127.0.0.1:8428).
func NewVM(baseURL string) *VM { return NewVMWithTimeout(baseURL, 15*time.Second) }

// NewVMWithTimeout is NewVM with another limit per request, for jobs whose
// queries outlast what a chart may take.
func NewVMWithTimeout(baseURL string, timeout time.Duration) *VM {
	return &VM{base: strings.TrimRight(baseURL, "/"), hc: &http.Client{Timeout: timeout}}
}

func escape(v string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(v)
}

// Write sends samples in Prometheus exposition format with millisecond timestamps.
func (v *VM) Write(ctx context.Context, samples []Sample) error {
	if len(samples) == 0 {
		return nil
	}
	var buf bytes.Buffer
	for _, s := range samples {
		if math.IsNaN(s.Value) || math.IsInf(s.Value, 0) {
			continue
		}
		buf.WriteString(s.Name)
		if len(s.Labels) > 0 {
			keys := make([]string, 0, len(s.Labels))
			for k := range s.Labels {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			buf.WriteByte('{')
			for i, k := range keys {
				if i > 0 {
					buf.WriteByte(',')
				}
				fmt.Fprintf(&buf, `%s="%s"`, k, escape(s.Labels[k]))
			}
			buf.WriteByte('}')
		}
		fmt.Fprintf(&buf, " %s %d\n", strconv.FormatFloat(s.Value, 'f', -1, 64), s.TS.UnixMilli())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.base+"/api/v1/import/prometheus", &buf)
	if err != nil {
		return err
	}
	resp, err := v.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("victoriametrics import: %s: %s", resp.Status, b)
	}
	return nil
}

// Same rules as custompoll.KeyValid and custompoll.FieldNameValid, kept here
// so metrics does not import custompoll.
var (
	pollerKeyRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
	pollerFieldRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// BuildPromQL returns the expressions for a chart kind.
func BuildPromQL(q Query) ([]Expr, error) {
	if q.TenantID <= 0 || q.DeviceID <= 0 {
		return nil, errors.New("tenant and device are required")
	}
	if !slices.Contains(Kinds, q.Kind) {
		return nil, fmt.Errorf("unknown chart kind %q", q.Kind)
	}
	sel := fmt.Sprintf(`tenant="%d",device="%d"`, q.TenantID, q.DeviceID)
	win := max(2*q.Step, 3*time.Minute)
	w := fmt.Sprintf("%ds", int(win.Seconds()))
	ifsel := fmt.Sprintf(`%s,ifindex="%d"`, sel, q.IfIndex)
	if q.Kind == "poller" || q.Kind == "poller_counter" || q.Kind == "poller_rows" {
		// The key and field go into the selector verbatim, so they must
		// match the definition rules exactly; anything else could break out
		// of the label value.
		if !pollerKeyRe.MatchString(q.Poller) {
			return nil, fmt.Errorf("invalid poller key %q", q.Poller)
		}
		psel := fmt.Sprintf(`%s,poller="%s"`, sel, q.Poller)
		if q.Kind == "poller_rows" {
			return []Expr{{"", fmt.Sprintf(`gnc_poller_rows{%s}`, psel)}}, nil
		}
		if !pollerFieldRe.MatchString(q.Field) {
			return nil, fmt.Errorf("invalid poller field %q", q.Field)
		}
		fsel := fmt.Sprintf(`%s,field="%s"`, psel, q.Field)
		if q.Kind == "poller_counter" {
			return []Expr{{"", fmt.Sprintf(`rate(gnc_poller_counter{%s}[%s])`, fsel, w)}}, nil
		}
		return []Expr{{"", fmt.Sprintf(`gnc_poller_value{%s}`, fsel)}}, nil
	}
	switch q.Kind {
	case "traffic":
		return []Expr{
			{"in", fmt.Sprintf(`rate(gnc_if_in_octets_total{%s}[%s]) * 8`, ifsel, w)},
			{"out", fmt.Sprintf(`rate(gnc_if_out_octets_total{%s}[%s]) * 8`, ifsel, w)},
		}, nil
	case "errors":
		return []Expr{
			{"in", fmt.Sprintf(`rate(gnc_if_in_errors_total{%s}[%s]) * 60`, ifsel, w)},
			{"out", fmt.Sprintf(`rate(gnc_if_out_errors_total{%s}[%s]) * 60`, ifsel, w)},
		}, nil
	case "discards":
		return []Expr{
			{"in", fmt.Sprintf(`rate(gnc_if_in_discards_total{%s}[%s]) * 60`, ifsel, w)},
			{"out", fmt.Sprintf(`rate(gnc_if_out_discards_total{%s}[%s]) * 60`, ifsel, w)},
		}, nil
	case "cpu":
		return []Expr{{"", fmt.Sprintf(`gnc_cpu_percent{%s}`, sel)}}, nil
	case "memory":
		return []Expr{{"", fmt.Sprintf(`gnc_mem_used_percent{%s}`, sel)}}, nil
	case "temperature":
		return []Expr{{"", fmt.Sprintf(`gnc_temperature_celsius{%s}`, sel)}}, nil
	case "voltage":
		return []Expr{{"", fmt.Sprintf(`gnc_voltage_volts{%s}`, sel)}}, nil
	case "sessions":
		return []Expr{{"", fmt.Sprintf(`gnc_sessions{%s}`, sel)}}, nil
	case "rtt":
		return []Expr{{"rtt", fmt.Sprintf(`gnc_icmp_rtt_ms{%s}`, sel)}}, nil
	case "loss":
		return []Expr{{"loss", fmt.Sprintf(`gnc_icmp_loss_ratio{%s} * 100`, sel)}}, nil
	default: // poll
		return []Expr{{"poll", fmt.Sprintf(`gnc_poll_duration_ms{%s}`, sel)}}, nil
	}
}

type rangeResp struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		Result []struct {
			Metric map[string]string `json:"metric"`
			Values [][2]any          `json:"values"`
		} `json:"result"`
	} `json:"data"`
}

// SparklineKinds lists the kinds Sparklines accepts.
var SparklineKinds = []string{"rtt", "cpu", "memory"}

// BuildSparklineQuery returns the one expression that covers all the devices.
// It has no tenant filter: the caller must pass only ids the user may see.
func BuildSparklineQuery(kind string, deviceIDs []int64) (string, error) {
	if len(deviceIDs) == 0 {
		return "", errors.New("devices are required")
	}
	ids := make([]string, len(deviceIDs))
	for i, id := range deviceIDs {
		if id <= 0 {
			return "", fmt.Errorf("invalid device id %d", id)
		}
		ids[i] = strconv.FormatInt(id, 10)
	}
	sel := fmt.Sprintf(`device=~"%s"`, strings.Join(ids, "|"))
	switch kind {
	case "rtt":
		return fmt.Sprintf(`gnc_icmp_rtt_ms{%s}`, sel), nil
	case "cpu":
		return fmt.Sprintf(`avg by (device)(gnc_cpu_percent{%s})`, sel), nil
	case "memory":
		return fmt.Sprintf(`gnc_mem_used_percent{%s}`, sel), nil
	}
	return "", fmt.Errorf("unknown sparkline kind %q", kind)
}

// Sparklines returns one line of points per device that has data. A device
// with several series (memory pools) gets the highest value at each time.
func (v *VM) Sparklines(ctx context.Context, deviceIDs []int64, kind string, start, end time.Time, step time.Duration) (map[int64][][2]float64, error) {
	expr, err := BuildSparklineQuery(kind, deviceIDs)
	if err != nil {
		return nil, err
	}
	rr, err := v.queryRange(ctx, expr, start, end, step)
	if err != nil {
		return nil, err
	}
	high := map[int64]map[float64]float64{} // device → time → value
	for _, r := range rr.Data.Result {
		id, err := strconv.ParseInt(r.Metric["device"], 10, 64)
		if err != nil {
			continue
		}
		if high[id] == nil {
			high[id] = map[float64]float64{}
		}
		for _, p := range points(r.Values) {
			if old, ok := high[id][p[0]]; !ok || p[1] > old {
				high[id][p[0]] = p[1]
			}
		}
	}
	out := map[int64][][2]float64{}
	for id, at := range high {
		out[id] = [][2]float64{}
		for _, ts := range slices.Sorted(maps.Keys(at)) {
			out[id] = append(out[id], [2]float64{ts, at[ts]})
		}
	}
	return out, nil
}

// LabeledSeries is one result series of QueryRange. Points are
// [unix seconds, value].
type LabeledSeries struct {
	Labels map[string]string
	Points [][2]float64
}

// QueryRange runs a PromQL expression over [start, end] with step and keeps
// each series' labels. The caller builds the expression, tenant filter
// included: never pass it text from a client.
func (v *VM) QueryRange(ctx context.Context, promql string, start, end time.Time, step time.Duration) ([]LabeledSeries, error) {
	rr, err := v.queryRange(ctx, promql, start, end, step)
	if err != nil {
		return nil, err
	}
	out := make([]LabeledSeries, 0, len(rr.Data.Result))
	for _, r := range rr.Data.Result {
		out = append(out, LabeledSeries{Labels: r.Metric, Points: points(r.Values)})
	}
	return out, nil
}

// queryRange runs one expression over [start, end] with step.
func (v *VM) queryRange(ctx context.Context, expr string, start, end time.Time, step time.Duration) (rangeResp, error) {
	var rr rangeResp
	u := fmt.Sprintf("%s/api/v1/query_range?%s", v.base, url.Values{
		"query": {expr},
		"start": {strconv.FormatInt(start.Unix(), 10)},
		"end":   {strconv.FormatInt(end.Unix(), 10)},
		"step":  {strconv.Itoa(int(step.Seconds()))},
		// Without this VictoriaMetrics aligns start and end to step for
		// its rollup cache and drops the newest partial step, so a chart
		// lags by up to one step (2 hours on the 30-day range).
		"nocache": {"1"},
	}.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return rr, err
	}
	resp, err := v.hc.Do(req)
	if err != nil {
		return rr, err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(&rr); err != nil {
		return rr, err
	}
	if rr.Status != "success" {
		return rr, fmt.Errorf("victoriametrics query: %s", rr.Error)
	}
	return rr, nil
}

// points parses the values of one result series, leaving out NaN and Inf.
func points(values [][2]any) [][2]float64 {
	out := [][2]float64{}
	for _, p := range values {
		ts, _ := p[0].(float64)
		vs, _ := p[1].(string)
		f, err := strconv.ParseFloat(vs, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			continue
		}
		out = append(out, [2]float64{ts, f})
	}
	return out
}

// Range runs the chart's expressions over [Start, End] with Step.
func (v *VM) Range(ctx context.Context, q Query) ([]Series, error) {
	exprs, err := BuildPromQL(q)
	if err != nil {
		return nil, err
	}
	out := []Series{}
	for _, e := range exprs {
		rr, err := v.queryRange(ctx, e.PromQL, q.Start, q.End, q.Step)
		if err != nil {
			return nil, err
		}
		for _, r := range rr.Data.Result {
			s := Series{Label: e.Label, Points: points(r.Values)}
			if s.Label == "" {
				for _, k := range []string{"descr", "sensor", "label", "row"} {
					if s.Label = r.Metric[k]; s.Label != "" {
						break
					}
				}
			}
			out = append(out, s)
		}
	}
	return out, nil
}

var ranges = map[string]struct{ span, step time.Duration }{
	"1h":  {time.Hour, time.Minute},
	"6h":  {6 * time.Hour, 2 * time.Minute},
	"24h": {24 * time.Hour, 5 * time.Minute},
	"7d":  {7 * 24 * time.Hour, 30 * time.Minute},
	"30d": {30 * 24 * time.Hour, 2 * time.Hour},
}

// RangeFor maps a preset ("1h", "6h", "24h", "7d", "30d") to start, end and step.
func RangeFor(preset string, now time.Time) (time.Time, time.Time, time.Duration, error) {
	r, ok := ranges[preset]
	if !ok {
		return time.Time{}, time.Time{}, 0, fmt.Errorf("unknown range %q", preset)
	}
	return now.Add(-r.span), now, r.step, nil
}
