package custompoll

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"

	"gncnms/internal/snmpx"
	"gncnms/internal/store"
)

// countingClient records the size of every Get and fails Gets that ask for a
// poisoned OID.
type countingClient struct {
	snmpx.Client
	mu     sync.Mutex
	sizes  []int
	poison string
}

func (c *countingClient) Get(ctx context.Context, oids ...string) (map[string]snmpx.Value, error) {
	c.mu.Lock()
	c.sizes = append(c.sizes, len(oids))
	c.mu.Unlock()
	for _, o := range oids {
		if c.poison != "" && snmpx.Normalize(o) == c.poison {
			return nil, errors.New("agent error")
		}
	}
	return c.Client.Get(ctx, oids...)
}

func scalarPoller(key, base string, n int) store.Poller {
	p := store.Poller{Key: key, Name: key, Kind: "scalar", IntervalSeconds: 60}
	for i := 1; i <= n; i++ {
		p.Definition.Fields = append(p.Definition.Fields, store.PollerField{
			Name: fmt.Sprintf("f%d", i), OID: fmt.Sprintf("%s.%d.0", base, i), Type: TypeGauge})
	}
	return p
}

func TestRunBatchScalarsMerged(t *testing.T) {
	data := map[string]snmpx.Value{}
	for i := 1; i <= 15; i++ {
		data[fmt.Sprintf(".1.3.6.1.4.1.1.%d.0", i)] = snmpx.Int(int64(i))
	}
	for i := 1; i <= 10; i++ {
		data[fmt.Sprintf(".1.3.6.1.4.1.2.%d.0", i)] = snmpx.Uint(uint64(100 + i))
	}
	c := &countingClient{Client: snmpx.NewFake(data)}
	ps := []store.Poller{scalarPoller("a", ".1.3.6.1.4.1.1", 15), scalarPoller("b", ".1.3.6.1.4.1.2", 10)}
	res := RunBatch(context.Background(), c, ps)
	if len(res) != 2 {
		t.Fatalf("results = %d", len(res))
	}
	for i, r := range res {
		if r.Err != nil || len(r.Rows) != 1 || r.Rows[0].Index != "0" {
			t.Fatalf("result %d: %+v", i, r)
		}
	}
	if res[0].Rows[0].Values["f15"] != 15.0 || res[1].Rows[0].Values["f10"] != 110.0 {
		t.Errorf("values: %v / %v", res[0].Rows[0].Values, res[1].Rows[0].Values)
	}
	total := 0
	for _, n := range c.sizes {
		if n > 20 {
			t.Errorf("a Get carried %d OIDs (max 20)", n)
		}
		total += n
	}
	if total != 25 || len(c.sizes) != 2 {
		t.Errorf("gets = %v, want 2 calls covering 25 OIDs", c.sizes)
	}
}

const optEntry = ".1.3.6.1.4.1.14988.1.1.19.1.1"

func opticalPoller(maxRows int) store.Poller {
	return store.Poller{Key: "demo.optical", Name: "Optik SFP", Kind: "table", IntervalSeconds: 60,
		Definition: store.PollerDefinition{Table: optEntry, MaxRows: maxRows, Label: "name", Graph: []string{"rx_dbm"},
			Fields: []store.PollerField{
				{Name: "name", OID: ".2", Type: TypeText},
				{Name: "rx", OID: ".10", Type: TypeGauge, Hidden: true},
				{Name: "rx_dbm", Formula: "rx/1000", Type: TypeGauge},
			}}}
}

func TestRunBatchTable(t *testing.T) {
	data := map[string]snmpx.Value{
		optEntry + ".2.10": snmpx.Str("sfp10"), optEntry + ".10.10": snmpx.Int(-5000),
		optEntry + ".2.2": snmpx.Str("sfp2"), optEntry + ".10.2": snmpx.Int(-26500),
		optEntry + ".2.1": snmpx.Str("sfp1"), optEntry + ".10.1": snmpx.Int(-7400),
	}
	res := RunBatch(context.Background(), snmpx.NewFake(data), []store.Poller{opticalPoller(2000)})
	r := res[0]
	if r.Err != nil || r.Truncated || len(r.Rows) != 3 {
		t.Fatalf("result: %+v", r)
	}
	var idx []string
	for _, row := range r.Rows {
		idx = append(idx, row.Index)
	}
	if strings.Join(idx, ",") != "1,2,10" {
		t.Errorf("row order = %v, want 1,2,10", idx)
	}
	if r.Rows[1].Values["name"] != "sfp2" || math.Abs(r.Rows[1].Values["rx_dbm"].(float64)+26.5) > 1e-9 {
		t.Errorf("row 2 = %v", r.Rows[1].Values)
	}
}

func TestRunBatchRaggedTable(t *testing.T) {
	data := map[string]snmpx.Value{
		optEntry + ".2.1": snmpx.Str("sfp1"), optEntry + ".10.1": snmpx.Int(-7400),
		optEntry + ".2.2": snmpx.Str("sfp2"), optEntry + ".10.2": snmpx.Int(-8000),
		optEntry + ".2.3":  snmpx.Str("sfp3"), // no rx for index 3
		optEntry + ".10.4": snmpx.Int(-9000),  // no name for index 4
	}
	r := RunBatch(context.Background(), snmpx.NewFake(data), []store.Poller{opticalPoller(2000)})[0]
	if r.Err != nil || len(r.Rows) != 4 {
		t.Fatalf("result: %+v", r)
	}
	row3 := r.Rows[2].Values
	if r.Rows[2].Index != "3" || row3["name"] != "sfp3" || row3["rx"] != nil || row3["rx_dbm"] != nil {
		t.Errorf("ragged row 3 = %v", row3)
	}
	if _, ok := row3["rx_dbm"]; !ok {
		t.Errorf("ragged row 3 must carry the field as nil: %v", row3)
	}
	if r.Rows[3].Values["name"] != nil || r.Rows[3].Values["rx_dbm"] != -9.0 {
		t.Errorf("ragged row 4 = %v", r.Rows[3].Values)
	}
}

func TestRunBatchMaxRows(t *testing.T) {
	data := map[string]snmpx.Value{}
	for i := 1; i <= 5; i++ {
		data[fmt.Sprintf("%s.2.%d", optEntry, i)] = snmpx.Str(fmt.Sprintf("sfp%d", i))
		data[fmt.Sprintf("%s.10.%d", optEntry, i)] = snmpx.Int(-1000)
	}
	r := RunBatch(context.Background(), snmpx.NewFake(data), []store.Poller{opticalPoller(2)})[0]
	if r.Err != nil || !r.Truncated || len(r.Rows) != 2 || r.Rows[1].Index != "2" {
		t.Fatalf("result: %+v", r)
	}
}

func TestRunBatchGetErrorIsolated(t *testing.T) {
	data := map[string]snmpx.Value{".1.3.6.1.4.1.1.1.0": snmpx.Int(1), ".1.3.6.1.4.1.2.1.0": snmpx.Int(2)}
	c := &countingClient{Client: snmpx.NewFake(data), poison: ".1.3.6.1.4.1.1.1.0"}
	ps := []store.Poller{scalarPoller("bad", ".1.3.6.1.4.1.1", 1), scalarPoller("good", ".1.3.6.1.4.1.2", 1), opticalPoller(10)}
	res := RunBatch(context.Background(), c, ps)
	if res[0].Err == nil {
		t.Errorf("poisoned poller must report an error")
	}
	if res[1].Err != nil || res[1].Rows[0].Values["f1"] != 2.0 {
		t.Errorf("other scalar affected: %+v", res[1])
	}
	if res[2].Err != nil {
		t.Errorf("table affected: %+v", res[2])
	}
}

func TestRunScalarsAllNilNoRow(t *testing.T) {
	data := map[string]snmpx.Value{".1.3.6.1.4.1.9.2.0": snmpx.Int(7)}
	missing := scalarPoller("t.none", ".1.3.6.1.4.1.8", 2)
	partial := scalarPoller("t.some", ".1.3.6.1.4.1.9", 2)
	res := RunBatch(context.Background(), snmpx.NewFake(data), []store.Poller{missing, partial})
	if res[0].Err != nil || len(res[0].Rows) != 0 {
		t.Errorf("all nil: %+v", res[0])
	}
	if res[1].Err != nil || len(res[1].Rows) != 1 || res[1].Rows[0].Values["f2"] != 7.0 || res[1].Rows[0].Values["f1"] != nil {
		t.Errorf("one value: %+v", res[1])
	}
}
