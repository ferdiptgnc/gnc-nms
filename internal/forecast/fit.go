// Package forecast predicts when a capacity series crosses its threshold.
package forecast

import (
	"math"
	"time"
)

const (
	minPoints = 7   // fewer valid points give no fit
	minR2     = 0.3 // below this the trend is too noisy to extrapolate
	maxDays   = 90  // forecast horizon

	recentSlots = 10   // StillRising looks at this many trailing days
	weekSlots   = 7    // and at this many, for a plateau shorter than that
	recentMin   = 5    // fewer valid points there say nothing
	recentShare = 0.25 // of the full-window slope the recent one must reach
)

// Fit is a least-squares line through a series with one value per day.
type Fit struct {
	Slope     float64 // change per day
	Intercept float64 // fitted value at index 0
	R2        float64 // coefficient of determination
	Current   float64 // last valid value
	Points    int     // number of valid values
	Len       int     // length of the series, gaps included
}

// gap reports whether y is no usable value: NaN or ±Inf.
func gap(y float64) bool { return math.IsNaN(y) || math.IsInf(y, 0) }

// LinearFit fits ys against its index. NaN and ±Inf entries are gaps: they are
// left out of the sums but keep their place on the x axis. It returns false when fewer
// than 7 entries are valid.
//
// A constant series has no variance to explain; its R2 is defined as 0, so a
// flat line never qualifies for a forecast.
func LinearFit(ys []float64) (Fit, bool) { return linearFit(ys, minPoints) }

// StillRising reports whether the series still climbs at its end, so that one
// which jumped once and then stayed flat is not extrapolated: the slope of the
// last 10 days, and that of the last 7, must reach a quarter of f's slope. It
// is false with fewer than 5 valid values in the last 10 days; the 7-day check
// is skipped with fewer than 5 in the last 7.
func StillRising(ys []float64, f Fit) bool {
	climbs := func(r Fit) bool { return r.Slope >= recentShare*f.Slope }
	tail := func(n int) []float64 { return ys[max(0, len(ys)-n):] }
	ten, ok := linearFit(tail(recentSlots), recentMin)
	if !ok || !climbs(ten) {
		return false
	}
	week, ok := linearFit(tail(weekSlots), recentMin)
	return !ok || climbs(week)
}

// linearFit is LinearFit with its minimum number of valid values.
func linearFit(ys []float64, atLeast int) (Fit, bool) {
	f := Fit{Len: len(ys)}
	var sumX, sumY float64
	lo, hi := math.Inf(1), math.Inf(-1)
	for i, y := range ys {
		if gap(y) {
			continue
		}
		f.Points++
		f.Current = y
		sumX += float64(i)
		sumY += y
		lo, hi = min(lo, y), max(hi, y)
	}
	if f.Points < atLeast {
		return Fit{}, false
	}
	if lo == hi {
		// Checked on the values: a rounded mean would leave a residual variance.
		f.Intercept = lo
		return f, true
	}

	meanX, meanY := sumX/float64(f.Points), sumY/float64(f.Points)
	var sxx, sxy, syy float64
	for i, y := range ys {
		if gap(y) {
			continue
		}
		dx, dy := float64(i)-meanX, y-meanY
		sxx += dx * dx
		sxy += dx * dy
		syy += dy * dy
	}
	f.Slope = sxy / sxx
	f.Intercept = meanY - f.Slope*meanX
	f.R2 = sxy * sxy / (sxx * syy)
	return f, true
}

// Crossing returns the local midnight, in today's Location, of the day the
// fitted line reaches threshold. It returns false unless the series is rising
// with R2 >= 0.3, both the fitted value at the last index and the current value
// are still below threshold, and the day is at most 90 days after today.
func Crossing(f Fit, threshold float64, today time.Time) (time.Time, bool) {
	last := f.Intercept + f.Slope*float64(f.Len-1)
	if f.Slope <= 0 || f.R2 < minR2 || last >= threshold || f.Current >= threshold {
		return time.Time{}, false
	}
	// The 1e-9 keeps float error in the fit from adding a day when the line
	// reaches threshold exactly on one. Compared as a float: a tiny slope would
	// overflow an int. At least 1: today's midnight is already past.
	days := max(1, math.Ceil((threshold-last)/f.Slope-1e-9))
	if days > maxDays {
		return time.Time{}, false
	}
	y, m, d := today.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, today.Location()).AddDate(0, 0, int(days)), true
}
