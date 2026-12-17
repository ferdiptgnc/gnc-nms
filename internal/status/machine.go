// Package status turns raw poll observations into device states while
// suppressing false alerts: a device is DOWN only after several consecutive
// failed cycles, a reboot is an event rather than an outage, flapping devices
// stop producing per-transition events, and devices behind a dead parent are
// UNREACHABLE instead of DOWN.
package status

import "time"

// Device statuses.
const (
	Unknown     = "unknown"
	Up          = "up"
	Warning     = "warning"
	Down        = "down"
	Flapping    = "flapping"
	Unreachable = "unreachable"
)

// Reason codes (translated by the UI).
const (
	ReasonICMPFailed = "icmp_failed"
	ReasonSNMPFailed = "snmp_failed"
	ReasonNoResponse = "no_response"
	ReasonParentDown = "parent_down"
)

// Config tunes the state machine.
type Config struct {
	DownAfter   int           // consecutive failed cycles before DOWN
	FlapChanges int           // more than this many confirmed changes in FlapWindow = flapping
	FlapWindow  time.Duration //
	FlapCalm    time.Duration // stable time needed to leave flapping
}

// DefaultConfig returns the spec defaults: 3 cycles, >4 changes in 15 min, 15 min calm.
func DefaultConfig() Config {
	return Config{DownAfter: 3, FlapChanges: 4, FlapWindow: 15 * time.Minute, FlapCalm: 15 * time.Minute}
}

// State is persisted per device between polls.
type State struct {
	Status      string      `json:"status"`
	Reason      string      `json:"reason"`
	Confirmed   string      `json:"confirmed"` // up | down | unreachable (ignores pending warnings)
	FailStreak  int         `json:"fail_streak"`
	Changes     []time.Time `json:"changes"`
	LastUptime  uint64      `json:"last_uptime"`
	StableSince time.Time   `json:"stable_since"`
	Flapping    bool        `json:"flapping"`
}

// Observation is one poll's outcome.
type Observation struct {
	At          time.Time
	ICMPOK      bool
	SNMPOK      bool
	SNMPEnabled bool   // device has SNMP credentials
	Uptime      uint64 // sysUpTime when SNMPOK
	ParentDown  bool   // parent device is down or unreachable
}

// Event is something worth logging or alerting on.
type Event struct {
	Kind   string // became_up | became_down | became_warning | unreachable | flapping_start | flapping_end | rebooted
	Reason string
}

// Next computes the new state and the events of this transition. It is pure.
func Next(cfg Config, prev State, ob Observation) (State, []Event) {
	st := prev
	st.Changes = append([]time.Time(nil), prev.Changes...)
	var evs []Event

	raw, reason := "", ""
	if ob.ICMPOK || ob.SNMPOK {
		st.FailStreak = 0
		raw = Up
		switch {
		case !ob.ICMPOK:
			reason = ReasonICMPFailed
		case ob.SNMPEnabled && !ob.SNMPOK:
			reason = ReasonSNMPFailed
		}
		if ob.SNMPOK {
			if prev.LastUptime > 0 && ob.Uptime < prev.LastUptime {
				evs = append(evs, Event{Kind: "rebooted"})
			}
			st.LastUptime = ob.Uptime
		}
	} else {
		st.FailStreak++
		switch {
		case ob.ParentDown:
			raw, reason = Unreachable, ReasonParentDown
		case st.FailStreak >= max(cfg.DownAfter, 1):
			raw, reason = Down, ReasonNoResponse
		default:
			raw, reason = Warning, ReasonNoResponse
		}
	}

	confirmed := prev.Confirmed
	if raw != Warning {
		confirmed = raw
	}
	changed := confirmed != prev.Confirmed
	if changed || st.StableSince.IsZero() {
		st.StableSince = ob.At
	}
	// Only up<->down transitions count toward flapping.
	if changed && (prev.Confirmed == Up || prev.Confirmed == Down) && (confirmed == Up || confirmed == Down) {
		st.Changes = append(st.Changes, ob.At)
	}
	cut := ob.At.Add(-cfg.FlapWindow)
	kept := st.Changes[:0]
	for _, c := range st.Changes {
		if c.After(cut) {
			kept = append(kept, c)
		}
	}
	st.Changes = kept
	st.Confirmed = confirmed

	switch {
	case !prev.Flapping && len(st.Changes) > cfg.FlapChanges:
		st.Flapping = true
		evs = append(evs, Event{Kind: "flapping_start"})
	case prev.Flapping && !ob.At.Before(st.StableSince.Add(cfg.FlapCalm)):
		st.Flapping = false
		st.Changes = nil
		evs = append(evs, Event{Kind: "flapping_end"})
		evs = append(evs, becameEvent(confirmed, reason)...)
	case !prev.Flapping && changed:
		evs = append(evs, becameEvent(confirmed, reason)...)
	}

	if raw == Warning && prev.Status != Warning && !st.Flapping {
		evs = append(evs, Event{Kind: "became_warning", Reason: reason})
	}

	switch {
	case st.Flapping:
		st.Status = Flapping
	default:
		st.Status = raw
	}
	st.Reason = reason
	return st, evs
}

func becameEvent(confirmed, reason string) []Event {
	switch confirmed {
	case Up:
		return []Event{{Kind: "became_up", Reason: reason}}
	case Down:
		return []Event{{Kind: "became_down", Reason: reason}}
	case Unreachable:
		return []Event{{Kind: "unreachable", Reason: reason}}
	}
	return nil
}
