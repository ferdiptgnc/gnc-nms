package custompoll

import (
	"context"
	"sort"
	"time"

	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// MaxOIDsPerGet bounds merged scalar GETs.
const MaxOIDsPerGet = 20

// Row is one result row: the SNMP index ("0" for a scalar) and every field's
// converted value (nil when the agent gave none).
type Row struct {
	Index  string
	Values map[string]any
}

// RunResult is the outcome of running one poller on one device.
type RunResult struct {
	Rows      []Row
	Truncated bool
	Err       error
	Duration  time.Duration
}

// RunBatch runs pollers against one device. Scalar fields of every poller are
// merged into GETs of at most MaxOIDsPerGet OIDs; each table column is one
// bounded walk. Results are in the same order as ps. The caller's context
// bounds the whole batch.
func RunBatch(ctx context.Context, c snmpx.Client, ps []store.Poller) []RunResult {
	out := make([]RunResult, len(ps))
	var scalars []int
	for i, p := range ps {
		if p.Kind == "table" {
			start := time.Now()
			out[i] = runTable(ctx, c, p)
			out[i].Duration = time.Since(start)
		} else {
			scalars = append(scalars, i)
		}
	}
	if len(scalars) > 0 {
		start := time.Now()
		runScalars(ctx, c, ps, scalars, out)
		d := time.Since(start)
		for _, i := range scalars {
			out[i].Duration = d
		}
	}
	return out
}

func oidFields(p store.Poller) []store.PollerField {
	var fs []store.PollerField
	for _, f := range p.Definition.Fields {
		if f.Formula == "" && f.OID != "" {
			fs = append(fs, f)
		}
	}
	return fs
}

// runScalars fetches every scalar OID in merged chunks. When a chunk fails
// for a reason other than the deadline, its pollers are fetched one by one
// so one poller's bad OID does not fail the others.
func runScalars(ctx context.Context, c snmpx.Client, ps []store.Poller, idx []int, out []RunResult) {
	type chunk struct {
		oids    []string
		pollers map[int]bool
	}
	var chunks []chunk
	seen := map[string]bool{}
	cur := chunk{pollers: map[int]bool{}}
	for _, i := range idx {
		for _, f := range oidFields(ps[i]) {
			o := snmpx.Normalize(f.OID)
			cur.pollers[i] = true
			if seen[o] {
				continue
			}
			seen[o] = true
			cur.oids = append(cur.oids, o)
			if len(cur.oids) == MaxOIDsPerGet {
				chunks = append(chunks, cur)
				cur = chunk{pollers: map[int]bool{}}
			}
		}
	}
	if len(cur.oids) > 0 {
		chunks = append(chunks, cur)
	}
	values := map[string]snmpx.Value{}
	failed := map[int]error{}
	for _, ch := range chunks {
		got, err := c.Get(ctx, ch.oids...)
		if err != nil {
			for i := range ch.pollers {
				failed[i] = err
			}
			continue
		}
		for k, v := range got {
			values[k] = v
		}
	}
	for _, i := range idx {
		err, bad := failed[i]
		if bad && ctx.Err() == nil {
			err = fetchOne(ctx, c, ps[i], values)
		}
		if err != nil {
			out[i] = RunResult{Err: err}
			continue
		}
		row := Row{Index: "0", Values: map[string]any{}}
		answered := false
		for _, f := range oidFields(ps[i]) {
			v := Convert(f, values[snmpx.Normalize(f.OID)])
			row.Values[f.Name] = v
			answered = answered || v != nil
		}
		if !answered { // the device has none of these objects: no data, not an error
			out[i] = RunResult{}
			continue
		}
		applyFormulas(ps[i], &row)
		out[i] = RunResult{Rows: []Row{row}}
	}
}

func fetchOne(ctx context.Context, c snmpx.Client, p store.Poller, values map[string]snmpx.Value) error {
	fs := oidFields(p)
	for start := 0; start < len(fs); start += MaxOIDsPerGet {
		var oids []string
		for _, f := range fs[start:min(start+MaxOIDsPerGet, len(fs))] {
			oids = append(oids, snmpx.Normalize(f.OID))
		}
		got, err := c.Get(ctx, oids...)
		if err != nil {
			return err
		}
		for k, v := range got {
			values[k] = v
		}
	}
	return nil
}

func runTable(ctx context.Context, c snmpx.Client, p store.Poller) RunResult {
	limit := p.Definition.MaxRows
	if limit <= 0 {
		limit = DefaultMaxRows
	}
	fs := oidFields(p)
	rows := map[string]*Row{}
	truncated := false
	for _, f := range fs {
		col := snmpx.Normalize(p.Definition.Table) + snmpx.Normalize(f.OID)
		pdus, more, err := c.WalkLimit(ctx, col, limit)
		if err != nil {
			return RunResult{Err: err}
		}
		truncated = truncated || more
		for _, pdu := range pdus {
			ix := snmpx.Index(pdu.OID, col)
			if ix == "" {
				continue
			}
			r, ok := rows[ix]
			if !ok {
				r = &Row{Index: ix, Values: map[string]any{}}
				rows[ix] = r
			}
			r.Values[f.Name] = Convert(f, pdu.Value)
		}
	}
	list := make([]Row, 0, len(rows))
	for _, r := range rows {
		list = append(list, *r)
	}
	sort.Slice(list, func(i, j int) bool { return snmpx.CompareOID(list[i].Index, list[j].Index) < 0 })
	if len(list) > limit { // ragged columns can add indexes beyond the limit
		list, truncated = list[:limit], true
	}
	for i := range list {
		for _, f := range fs { // every field present, nil when a column lacked it
			if _, ok := list[i].Values[f.Name]; !ok {
				list[i].Values[f.Name] = nil
			}
		}
		for _, f := range p.Definition.Fields {
			if f.Index != "" {
				list[i].Values[f.Name] = IndexValue(f, list[i].Index)
			}
		}
		applyFormulas(p, &list[i])
	}
	return RunResult{Rows: list, Truncated: truncated}
}

// applyFormulas computes formula fields from the row's gauge inputs; a
// missing input or a division by zero leaves the field nil.
func applyFormulas(p store.Poller, r *Row) {
	inputs := map[string]bool{}
	vars := map[string]float64{}
	for _, f := range p.Definition.Fields {
		if f.Formula == "" && f.Type == TypeGauge {
			inputs[f.Name] = true
			if x, ok := floatOf(r.Values[f.Name]); ok {
				vars[f.Name] = x
			}
		}
	}
	for _, f := range p.Definition.Fields {
		if f.Formula == "" {
			continue
		}
		r.Values[f.Name] = nil
		e, err := ParseFormula(f.Formula, inputs)
		if err != nil {
			continue
		}
		if v, ok := e.Eval(vars); ok {
			r.Values[f.Name] = v
		}
	}
}
