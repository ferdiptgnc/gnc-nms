// Package availability turns status periods into daily and monthly availability
// figures. It is pure: no database and no clock.
//
// Every figure covers the monitored window: [from, min(to, now)) minus the
// monitor gaps, with an open period running to the end of that window. Instants
// are cut to whole seconds, so day, month and tenant sums agree exactly.
package availability

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"gncnms/internal/store"
)

const (
	statusUp          = "up"
	statusDown        = "down"
	statusUnreachable = "unreachable"

	dateLayout = "2006-01-02"
)

// Day is one calendar day. Up, Down and Unreach are seconds.
type Day struct {
	Date    string   `json:"date"`
	Up      int64    `json:"up"`
	Down    int64    `json:"down"`
	Unreach int64    `json:"unreach"`
	Pct     *float64 `json:"pct"`
	State   string   `json:"state"` // "ok", "minor", "breach" or "none"
}

// DeviceMonth is one device's month.
type DeviceMonth struct {
	DeviceID *int64   `json:"device_id"`
	Hostname string   `json:"hostname"`
	Days     []Day    `json:"days"`
	Achieved *float64 `json:"achieved"`
	DownS    int64    `json:"down_s"`
	UnreachS int64    `json:"unreach_s"`
}

// TenantMonth is a customer's month over all its devices. DownS and UnreachS are
// device seconds; OutageS is the time at least one device was not up.
type TenantMonth struct {
	TenantID int64    `json:"tenant_id"`
	Name     string   `json:"name"`
	Target   float64  `json:"target"`
	Days     []Day    `json:"days"`
	Achieved *float64 `json:"achieved"`
	OutageS  int64    `json:"outage_s"`
	DownS    int64    `json:"down_s"`
	UnreachS int64    `json:"unreach_s"`
	DataFrom *string  `json:"data_from"`
}

// Incident is one down or unreachable spell. StartedAt and EndedAt are the real
// times; DurationS counts only the monitored time inside the month, and Clipped
// says that this is less than the whole spell (up to now while it is ongoing).
type Incident struct {
	Hostname  string     `json:"hostname"`
	Status    string     `json:"status"`
	Reason    string     `json:"reason"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
	DurationS int64      `json:"duration_s"`
	Clipped   bool       `json:"clipped"`
}

// MonthBounds parses "YYYY-MM" and returns local midnight of its first day, that
// of the next month, and the number of days.
func MonthBounds(month string, loc *time.Location) (from, to time.Time, days int, err error) {
	m, err := time.Parse("2006-01", month)
	if err != nil {
		return from, to, 0, fmt.Errorf("month %q: want YYYY-MM", month)
	}
	from = time.Date(m.Year(), m.Month(), 1, 0, 0, 0, 0, loc)
	to = time.Date(m.Year(), m.Month()+1, 1, 0, 0, 0, 0, loc)
	return from, to, m.AddDate(0, 1, -1).Day(), nil
}

// Devices returns the month of every device that has a period, sorted by
// hostname.
func Devices(periods []store.Period, gaps [][2]time.Time, from, to, now time.Time, loc *time.Location, target float64) []DeviceMonth {
	w := newWindow(gaps, from, to, now)
	bounds := dayBounds(from, to, loc)
	out := []DeviceMonth{}
	for _, ps := range byDevice(periods) {
		last := ps[len(ps)-1] // carries the current hostname
		d := DeviceMonth{DeviceID: last.DeviceID, Hostname: last.Hostname, Days: newDays(bounds, loc)}
		for _, p := range ps {
			for _, s := range w.monitored(p) {
				addToDays(d.Days, bounds, p.Status, s)
			}
		}
		var up int64
		for i := range d.Days {
			day := &d.Days[i]
			day.rate(target)
			up += day.Up
			d.DownS += day.Down
			d.UnreachS += day.Unreach
		}
		d.Achieved = percent(up, up+d.DownS+d.UnreachS)
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b DeviceMonth) int {
		return cmp.Or(cmp.Compare(a.Hostname, b.Hostname), cmp.Compare(deref(a.DeviceID), deref(b.DeviceID)))
	})
	return out
}

// Tenant sums one customer's devices, as returned by Devices for the same month;
// periods are that customer's periods.
func Tenant(devs []DeviceMonth, periods []store.Period, gaps [][2]time.Time, from, to, now time.Time, loc *time.Location, id int64, name string, target float64) TenantMonth {
	t := TenantMonth{TenantID: id, Name: name, Target: target, Days: newDays(dayBounds(from, to, loc), loc)}
	var up int64
	for i := range t.Days {
		day := &t.Days[i]
		for _, d := range devs {
			day.Up += d.Days[i].Up
			day.Down += d.Days[i].Down
			day.Unreach += d.Days[i].Unreach
		}
		day.rate(target)
		up += day.Up
		t.DownS += day.Down
		t.UnreachS += day.Unreach
	}
	t.Achieved = percent(up, up+t.DownS+t.UnreachS)

	w := newWindow(gaps, from, to, now)
	var outages []span
	var first time.Time
	for _, p := range periods {
		if first.IsZero() || p.StartedAt.Before(first) {
			first = p.StartedAt
		}
		if isOutage(p.Status) {
			outages = append(outages, w.monitored(p)...)
		}
	}
	t.OutageS = seconds(union(outages))
	if first.After(from) {
		date := first.In(loc).Format(dateLayout)
		t.DataFrom = &date
	}
	return t
}

// Incidents returns the n longest down or unreachable spells of the month.
// Touching periods of one device and status are one spell.
func Incidents(periods []store.Period, gaps [][2]time.Time, from, to, now time.Time, n int) []Incident {
	w := newWindow(gaps, from, to, now)
	out := []Incident{}
	for _, ps := range byDevice(periods) {
		for _, p := range merge(ps) {
			if !isOutage(p.Status) {
				continue
			}
			d := seconds(w.monitored(p))
			if d == 0 {
				continue
			}
			end := now
			if p.EndedAt != nil {
				end = *p.EndedAt
			}
			out = append(out, Incident{Hostname: p.Hostname, Status: p.Status, Reason: p.Reason,
				StartedAt: p.StartedAt, EndedAt: p.EndedAt, DurationS: d,
				Clipped: d != seconds([]span{newSpan(p.StartedAt, end)})})
		}
	}
	// Ties: earliest first, then by hostname, so the order is stable.
	slices.SortFunc(out, func(a, b Incident) int {
		return cmp.Or(cmp.Compare(b.DurationS, a.DurationS), a.StartedAt.Compare(b.StartedAt), cmp.Compare(a.Hostname, b.Hostname))
	})
	return out[:min(len(out), n)]
}

// byDevice groups the periods per device, each group ordered by start. Rows of
// deleted devices have no id and are grouped by hostname.
func byDevice(periods []store.Period) [][]store.Period {
	type key struct {
		id       int64
		hostname string
	}
	index := map[key]int{}
	var groups [][]store.Period
	for _, p := range periods {
		k := key{id: deref(p.DeviceID)}
		if p.DeviceID == nil {
			k.hostname = p.Hostname
		}
		i, ok := index[k]
		if !ok {
			i = len(groups)
			index[k] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], p)
	}
	for _, g := range groups {
		slices.SortStableFunc(g, func(a, b store.Period) int { return a.StartedAt.Compare(b.StartedAt) })
	}
	return groups
}

// merge joins periods of one device, ordered by start, where one ends exactly as
// the next one with the same status starts.
func merge(ps []store.Period) []store.Period {
	out := ps[:1:1]
	for _, p := range ps[1:] {
		last := &out[len(out)-1]
		if last.Status != p.Status || last.EndedAt == nil || !last.EndedAt.Equal(p.StartedAt) {
			out = append(out, p)
			continue
		}
		last.EndedAt = p.EndedAt
		last.Hostname = p.Hostname
		last.Reason = cmp.Or(last.Reason, p.Reason) // backfilled rows have none
	}
	return out
}

// span is a half-open interval [start, end).
type span struct{ start, end time.Time }

func newSpan(start, end time.Time) span {
	return span{start.Truncate(time.Second), end.Truncate(time.Second)}
}

func (s span) clip(to span) (span, bool) {
	if to.start.After(s.start) {
		s.start = to.start
	}
	if to.end.Before(s.end) {
		s.end = to.end
	}
	return s, s.start.Before(s.end)
}

// union returns the spans merged into disjoint ones, ordered by start.
func union(spans []span) []span {
	slices.SortFunc(spans, func(a, b span) int { return a.start.Compare(b.start) })
	var out []span
	for _, s := range spans {
		if n := len(out); n > 0 && !s.start.After(out[n-1].end) {
			if s.end.After(out[n-1].end) {
				out[n-1].end = s.end
			}
			continue
		}
		out = append(out, s)
	}
	return out
}

func seconds(spans []span) (total int64) {
	for _, s := range spans {
		total += int64(s.end.Sub(s.start) / time.Second)
	}
	return total
}

// window is the monitored part of a month.
type window struct {
	span
	gaps []span // disjoint, ordered
}

func newWindow(gaps [][2]time.Time, from, to, now time.Time) window {
	if now.Before(to) {
		to = now
	}
	w := window{span: newSpan(from, to)}
	all := make([]span, 0, len(gaps))
	for _, g := range gaps {
		all = append(all, newSpan(g[0], g[1]))
	}
	w.gaps = union(all)
	return w
}

// monitored returns the parts of p inside the window and outside every gap.
func (w window) monitored(p store.Period) []span {
	end := w.end
	if p.EndedAt != nil {
		end = *p.EndedAt
	}
	s, ok := newSpan(p.StartedAt, end).clip(w.span)
	if !ok {
		return nil
	}
	var out []span
	for _, g := range w.gaps {
		cut, ok := g.clip(s)
		if !ok {
			continue
		}
		if s.start.Before(cut.start) {
			out = append(out, span{s.start, cut.start})
		}
		s.start = cut.end
	}
	if s.start.Before(s.end) {
		out = append(out, s)
	}
	return out
}

// dayBounds returns the local midnights from from to to, both included.
func dayBounds(from, to time.Time, loc *time.Location) []time.Time {
	y, m, d := from.In(loc).Date()
	bounds := []time.Time{from}
	for i := 1; bounds[len(bounds)-1].Before(to); i++ {
		bounds = append(bounds, time.Date(y, m, d+i, 0, 0, 0, 0, loc))
	}
	return bounds
}

func newDays(bounds []time.Time, loc *time.Location) []Day {
	days := make([]Day, len(bounds)-1)
	for i := range days {
		days[i] = Day{Date: bounds[i].In(loc).Format(dateLayout), State: "none"}
	}
	return days
}

func addToDays(days []Day, bounds []time.Time, status string, s span) {
	for i := range days {
		part, ok := s.clip(span{bounds[i], bounds[i+1]})
		if !ok {
			continue
		}
		n := seconds([]span{part})
		switch status {
		case statusUp:
			days[i].Up += n
		case statusDown:
			days[i].Down += n
		case statusUnreachable:
			days[i].Unreach += n
		}
	}
}

// rate sets Pct and State from the day's seconds.
func (d *Day) rate(target float64) {
	d.Pct = percent(d.Up, d.Up+d.Down+d.Unreach)
	switch {
	case d.Pct == nil:
		d.State = "none"
	case d.Down+d.Unreach == 0:
		d.State = "ok"
	case *d.Pct >= target:
		d.State = "minor"
	default:
		d.State = "breach"
	}
}

// percent returns 100 × up / total, or nil when nothing was monitored.
func percent(up, total int64) *float64 {
	if total == 0 {
		return nil
	}
	p := 100 * float64(up) / float64(total)
	return &p
}

func isOutage(status string) bool { return status == statusDown || status == statusUnreachable }

// deref returns the device id, or 0 for a deleted device; ids start at 1.
func deref(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}
