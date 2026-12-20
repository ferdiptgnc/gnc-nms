package custompoll

import (
	"math"
	"strings"
	"testing"
)

func TestFormula(t *testing.T) {
	allowed := map[string]bool{"used": true, "size": true, "a": true, "b": true}
	ok := []struct {
		src  string
		vars map[string]float64
		want float64
	}{
		{"used/size*100", map[string]float64{"used": 25, "size": 200}, 12.5},
		{"-a+b*2", map[string]float64{"a": 1, "b": 3}, 5},
		{"(a+b)*2", map[string]float64{"a": 1, "b": 3}, 8},
		{"min(a,b)", map[string]float64{"a": 1, "b": 3}, 1},
		{"max(a, b)", map[string]float64{"a": 1, "b": 3}, 3},
		{"abs(-a)", map[string]float64{"a": 4}, 4},
		{"a - b - 1", map[string]float64{"a": 10, "b": 3}, 6},
		{"a / b / 2", map[string]float64{"a": 12, "b": 3}, 2},
		{"--a", map[string]float64{"a": 2}, 2},
		{"2.5e1 + .5", nil, 25.5},
	}
	for _, c := range ok {
		e, err := ParseFormula(c.src, allowed)
		if err != nil {
			t.Errorf("%q: parse error %v", c.src, err)
			continue
		}
		got, good := e.Eval(c.vars)
		if !good || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%q = %v, %v; want %v", c.src, got, good, c.want)
		}
	}

	noValue := []struct {
		src  string
		vars map[string]float64
	}{
		{"a/b", map[string]float64{"a": 1, "b": 0}},
		{"a+b", map[string]float64{"a": 1}},
		{"a*b", map[string]float64{"a": math.MaxFloat64, "b": math.MaxFloat64}},
	}
	for _, c := range noValue {
		e, err := ParseFormula(c.src, allowed)
		if err != nil {
			t.Fatalf("%q: %v", c.src, err)
		}
		if v, good := e.Eval(c.vars); good {
			t.Errorf("%q with %v = %v, want no value", c.src, c.vars, v)
		}
	}

	bad := []string{"", "a+", "foo(a)", "a b", "c+1", "min(a)", "abs(a,b)", "(a", "a)", "1..2", "a$", strings.Repeat("a+", 100) + "a"}
	for _, src := range bad {
		if _, err := ParseFormula(src, allowed); err == nil {
			t.Errorf("%q: parse succeeded, want error", src)
		}
	}

	e, _ := ParseFormula("used/size*100+used", allowed)
	if got := strings.Join(e.Vars(), ","); got != "size,used" {
		t.Errorf("Vars = %q, want size,used", got)
	}
}

func FuzzParseFormula(f *testing.F) {
	for _, s := range []string{"used/size*100", "-a+b*2", "min(a,max(b,1))", "abs(-(a))", "((((a))))", "1/0", "a--b"} {
		f.Add(s)
	}
	allowed := map[string]bool{"a": true, "b": true, "used": true, "size": true}
	f.Fuzz(func(t *testing.T, src string) {
		e, err := ParseFormula(src, allowed)
		if err != nil {
			return
		}
		vars := map[string]float64{}
		for _, v := range e.Vars() {
			vars[v] = 1
		}
		e.Eval(vars)
	})
}
