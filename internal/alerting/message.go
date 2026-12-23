package alerting

import (
	"fmt"
	"strings"
	"time"

	"gncnms/internal/notify"
	"gncnms/internal/store"
)

// wib is Western Indonesia Time (UTC+7, no daylight saving).
var wib = time.FixedZone("WIB", 7*3600)

func timeText(t time.Time) string { return t.In(wib).Format("15:04 WIB, 02 Jan 2006") }

func secondsDur(s int) time.Duration { return time.Duration(s) * time.Second }

// durationText renders a duration in Indonesian ("12 menit", "2 jam 5 menit").
func durationText(d time.Duration) string {
	m := int(d.Round(time.Minute).Minutes())
	switch {
	case d < time.Minute:
		return "kurang dari 1 menit"
	case m < 60:
		return fmt.Sprintf("%d menit", m)
	case m < 24*60:
		if m%60 == 0 {
			return fmt.Sprintf("%d jam", m/60)
		}
		return fmt.Sprintf("%d jam %d menit", m/60, m%60)
	}
	return fmt.Sprintf("%d hari %d jam", m/(24*60), (m%(24*60))/60)
}

var kindLabel = map[string]string{
	KindDeviceDown:  "DOWN",
	KindPortDown:    "PORT DOWN",
	KindCPUHigh:     "CPU TINGGI",
	KindMemHigh:     "MEMORI TINGGI",
	KindTempHigh:    "SUHU TINGGI",
	KindIfUtilHigh:  "TRAFIK TINGGI",
	KindIfErrors:    "ERROR PORT",
	KindICMPLoss:    "PACKET LOSS",
	KindICMPRTTHigh: "LATENSI TINGGI",
	KindPollerValue: "NILAI POLLER",
	KindDHCPPool:    "Pool DHCP penuh",
}

func severityIcon(sev string) string {
	switch sev {
	case "critical":
		return "🔴"
	case "info":
		return "🔵"
	}
	return "🟠"
}

// targetSep parts the device from the port, sensor or pool in an alert title.
const targetSep = " — "

func target(d store.Device, label string) string {
	s := fmt.Sprintf("%s (%s)", d.Hostname, d.IP)
	if label != "" {
		s += targetSep + label
	}
	return s
}

// TitleTarget is the port, sensor or pool an alert title names after its
// device, "" when it names none. It splits after the device's "(ip)", so a
// separator inside the label stays part of it.
func TitleTarget(title string) string {
	_, label, _ := strings.Cut(title, ")"+targetSep)
	return label
}

func firingMessage(r store.Rule, d store.Device, c check, at time.Time) notify.Message {
	icon := severityIcon(r.Severity)
	if r.Kind == KindDeviceDown {
		icon = "🔴"
	}
	body := []string{c.detail, "Aturan: " + r.Name, "Pelanggan: " + d.TenantName, "Waktu: " + timeText(at)}
	return notify.Message{
		Title:    fmt.Sprintf("%s %s: %s", icon, kindLabel[r.Kind], target(d, c.label)),
		Body:     strings.Join(nonEmpty(body), "\n"),
		Severity: r.Severity, Kind: r.Kind, Tenant: d.TenantName, Device: d.Hostname, IP: d.IP, At: at,
	}
}

func resolvedMessage(r store.Rule, d store.Device, label string, started, at time.Time) notify.Message {
	body := []string{
		r.Name + " sudah normal kembali.",
		"Durasi gangguan: " + durationText(at.Sub(started)),
		"Pelanggan: " + d.TenantName,
		"Waktu: " + timeText(at),
	}
	return notify.Message{
		Title:    "✅ PULIH: " + target(d, label),
		Body:     strings.Join(body, "\n"),
		Severity: r.Severity, Resolved: true, Kind: r.Kind, Tenant: d.TenantName, Device: d.Hostname, IP: d.IP, At: at,
	}
}

func nonEmpty(ss []string) []string {
	out := ss[:0]
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
