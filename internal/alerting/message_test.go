package alerting

import (
	"testing"
	"time"

	"gncnms/internal/store"
)

func TestTitleTarget(t *testing.T) {
	d := store.Device{Hostname: "core-01", IP: "10.0.0.1"}
	for _, label := range []string{"", "ether1", "Gi1/0/48 (uplink — core)", "Optik SFP sfp-sfpplus2", "pool pool-tamu"} {
		m := firingMessage(store.Rule{Kind: KindPortDown}, d, check{label: label}, time.Now())
		if got := TitleTarget(m.Title); got != label {
			t.Errorf("TitleTarget(%q) = %q, want %q", m.Title, got, label)
		}
	}
	if got := TitleTarget("CPU"); got != "" {
		t.Errorf("a title without a target: %q", got)
	}
}
