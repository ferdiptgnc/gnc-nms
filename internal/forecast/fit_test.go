package forecast

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

var today = time.Date(2026, 3, 10, 15, 30, 0, 0, time.UTC)

// line returns n values start, start+step, ...
func line(n int, start, step float64) []float64 {
	ys := make([]float64, n)
	for i := range ys {
		ys[i] = start + step*float64(i)
	}
	return ys
}

func mustFit(t *testing.T, ys []float64) Fit {
	t.Helper()
	f, ok := LinearFit(ys)
	if !ok {
		t.Fatalf("LinearFit(%v) = false", ys)
	}
	return f
}

// built returns a 30-point fit of slope per day ending at fitted and current.
func built(slope, fitted, current float64) Fit {
	return Fit{Slope: slope, Intercept: fitted - slope*29, R2: 1, Current: current, Points: 30, Len: 30}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func noCrossing(t *testing.T, f Fit, threshold float64) {
	t.Helper()
	if day, ok := Crossing(f, threshold, today); ok {
		t.Errorf("Crossing(%+v, %v) = %v, want none", f, threshold, day)
	}
}

func TestLinearFitPerfectLine(t *testing.T) {
	f := mustFit(t, line(15, 10, 2))
	if !near(f.Slope, 2) || !near(f.Intercept, 10) || !near(f.R2, 1) || f.Current != 38 || f.Points != 15 || f.Len != 15 {
		t.Errorf("fit = %+v", f)
	}
}

func TestLinearFitKeepsIndexAcrossGaps(t *testing.T) {
	nan := math.NaN()
	f := mustFit(t, []float64{nan, 12, 14, nan, 18, 20, 22, 24, 26, nan})
	if !near(f.Slope, 2) || !near(f.Intercept, 10) || !near(f.R2, 1) || f.Current != 26 || f.Points != 7 || f.Len != 10 {
		t.Errorf("fit = %+v", f)
	}
}

func TestLinearFitConstantSeriesHasZeroR2(t *testing.T) {
	// 0.1 has no exact binary form, so the mean carries rounding error.
	for _, v := range []float64{50, 0.1} {
		f := mustFit(t, line(30, v, 0))
		if f.Slope != 0 || f.R2 != 0 || f.Current != v {
			t.Errorf("fit of constant %v = %+v", v, f)
		}
	}
}

func TestTooFewPoints(t *testing.T) {
	nan := math.NaN()
	if f, ok := LinearFit([]float64{1, nan, 2, 3, nan, 4, 5, 6, nan}); ok {
		t.Errorf("fit of 6 points = %+v, want none", f)
	}
	if f, ok := LinearFit(nil); ok {
		t.Errorf("fit of no points = %+v, want none", f)
	}
}

func TestCrossingDays(t *testing.T) {
	f := built(2, 92, 92)
	got, ok := Crossing(f, 100, today)
	want := time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)
	if !ok || !got.Equal(want) {
		t.Errorf("Crossing = %v, %v; want %v", got, ok, want)
	}

	// A part of a day rounds up.
	got, ok = Crossing(f, 99, today)
	if !ok || !got.Equal(want) {
		t.Errorf("Crossing(99) = %v, %v; want %v", got, ok, want)
	}

	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	got, ok = Crossing(f, 100, time.Date(2026, 3, 10, 2, 0, 0, 0, jakarta))
	want = time.Date(2026, 3, 14, 0, 0, 0, 0, jakarta)
	if !ok || !got.Equal(want) || got.Location() != jakarta {
		t.Errorf("Crossing in Jakarta = %v, %v; want %v", got, ok, want)
	}
}

func TestNoCrossingWhenFlatOrDeclining(t *testing.T) {
	noCrossing(t, mustFit(t, line(30, 50, 0)), 100)
	noCrossing(t, mustFit(t, line(30, 80, -1)), 100)
	noCrossing(t, built(0, 92, 92), 100)
	noCrossing(t, built(-1, 92, 92), 100)
}

func TestNoCrossingWhenNoisy(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	ys := make([]float64, 30)
	for i := range ys {
		ys[i] = 50 + r.Float64()*10 - 5
	}
	f := mustFit(t, ys)
	if f.Slope <= 0 || f.R2 >= 0.3 {
		t.Fatalf("want a rising, noisy fit, got %+v", f)
	}
	threshold := math.Max(f.Current, f.Intercept+f.Slope*29) + f.Slope
	noCrossing(t, f, threshold)
	// R2 is the only thing that rejects it.
	f.R2 = 0.3
	if _, ok := Crossing(f, threshold, today); !ok {
		t.Errorf("Crossing(%+v, %v) = false with R2 0.3", f, threshold)
	}
}

func TestNoCrossingBeyond90Days(t *testing.T) {
	noCrossing(t, built(1, 9, 9), 100)
	got, ok := Crossing(built(1, 10, 10), 100, today)
	want := time.Date(2026, 6, 8, 0, 0, 0, 0, time.UTC)
	if !ok || !got.Equal(want) {
		t.Errorf("Crossing at 90 days = %v, %v; want %v", got, ok, want)
	}
	noCrossing(t, built(1e-300, 10, 10), 100)
}

func TestNoCrossingWhenAlreadyAbove(t *testing.T) {
	noCrossing(t, built(2, 101, 92), 100) // fitted above, current below
	noCrossing(t, built(2, 100, 92), 100) // fitted at the threshold
	noCrossing(t, built(2, 92, 101), 100) // current above, fitted below
	noCrossing(t, built(2, 92, 100), 100) // current at the threshold
}

func TestSpikeDay(t *testing.T) {
	ys := line(30, 20, 0)
	ys[29] = 95
	f := mustFit(t, ys)
	if f.R2 >= 0.3 {
		t.Errorf("R2 = %v, want < 0.3", f.R2)
	}
	noCrossing(t, f, 100)
}

// These lines reach the threshold exactly on a day, but the fit's rounding puts
// the quotient a hair above the whole number.
func TestCrossingExactlyOnADay(t *testing.T) {
	for _, c := range []struct {
		step, threshold float64
		want            time.Time
	}{
		{0.2, 26.8, time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC)}, // 5 days
		{0.7, 103.3, time.Date(2026, 6, 8, 0, 0, 0, 0, time.UTC)}, // 90 days, the limit
	} {
		got, ok := Crossing(mustFit(t, line(30, 20, c.step)), c.threshold, today)
		if !ok || !got.Equal(c.want) {
			t.Errorf("Crossing(step %v, %v) = %v, %v; want %v", c.step, c.threshold, got, ok, c.want)
		}
	}
}

// Today's midnight is already past, so the earliest crossing is tomorrow.
func TestCrossingIsNeverToday(t *testing.T) {
	got, ok := Crossing(built(2, 100-1e-10, 92), 100, today)
	want := time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC)
	if !ok || !got.Equal(want) {
		t.Errorf("Crossing = %v, %v; want %v", got, ok, want)
	}
}

func TestLinearFitSkipsInfinities(t *testing.T) {
	for _, bad := range []float64{math.Inf(1), math.Inf(-1)} {
		ys := line(30, 10, 2)
		ys[5], ys[29] = bad, bad
		f := mustFit(t, ys)
		if !near(f.Slope, 2) || !near(f.Intercept, 10) || !near(f.R2, 1) || f.Current != 66 || f.Points != 28 || f.Len != 30 {
			t.Errorf("fit with %v = %+v", bad, f)
		}
	}
}

func TestStillRising(t *testing.T) {
	gapsAt := func(ys []float64, idx ...int) []float64 {
		for _, i := range idx {
			ys[i] = math.NaN()
		}
		return ys
	}
	// paused rises for 20 days and then holds, with the given slope after.
	paused := func(after float64) []float64 {
		ys := line(30, 0, 1)
		for i := 20; i < 30; i++ {
			ys[i] = 20 + after*float64(i-20)
		}
		return ys
	}
	for _, c := range []struct {
		name string
		ys   []float64
		want bool
	}{
		{"straight line", line(30, 40, 1), true},
		{"flat for the last 10 days", paused(0), false},
		{"still climbing at half the rate", paused(0.5), true},
		{"5 valid days of the last 10", gapsAt(line(30, 40, 1), 20, 21, 22, 23, 24), true},
		{"4 valid days of the last 10", gapsAt(line(30, 40, 1), 20, 21, 22, 23, 24, 25), false},
	} {
		if got := StillRising(c.ys, mustFit(t, c.ys)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
