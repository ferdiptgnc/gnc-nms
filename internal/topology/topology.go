// Package topology builds the network map graph from monitored devices.
package topology

import (
	"fmt"

	"gncnms/internal/status"
	"gncnms/internal/store"
)

// Node is a device on the map, a neighbour that is not monitored, or the
// external node that stands for every parent and neighbour outside the
// viewer's scope.
type Node struct {
	ID         string  `json:"id"` // "d:<deviceId>", "u:<key>" or "ext:gnc"
	DeviceID   int64   `json:"device_id,omitempty"`
	Name       string  `json:"name"`
	IP         string  `json:"ip"`
	Status     string  `json:"status"`
	Reason     string  `json:"reason"` // the device's status_reason code
	Vendor     string  `json:"vendor"`
	Model      string  `json:"model"`
	TenantID   int64   `json:"tenant_id"`
	TenantName string  `json:"tenant_name"`
	Site       string  `json:"site"` // site key
	RTTms      float64 `json:"rtt_ms"`
	External   bool    `json:"external"`
	// Unmonitored: a neighbour no monitored device matches. Its Name and IP are
	// what the neighbours reported, and it has no status.
	Unmonitored bool `json:"unmonitored"`
}

// Site is one location of one tenant; the map draws it as a box.
type Site struct {
	Key      string `json:"key"` // "<tenantId>|<location or empty>"
	Label    string `json:"label"`
	TenantID int64  `json:"tenant_id"`
}

// Edge is a link between two nodes.
type Edge struct {
	ID       string   `json:"id"`
	From     string   `json:"from"` // the parent, for Kind "parent" or Parent
	To       string   `json:"to"`
	Kind     string   `json:"kind"` // "parent" | "lldp" | "cdp" | "mndp"
	FromPort string   `json:"from_port"`
	ToPort   string   `json:"to_port"`
	Status   string   `json:"status"` // "up" | "down" | "stale"
	Util     *float64 `json:"util"`   // nil when unknown
	SpeedBps int64    `json:"speed_bps"`
	InBps    float64  `json:"in_bps"`
	OutBps   float64  `json:"out_bps"`
	Parent   bool     `json:"parent"` // a physical link that replaces a parent edge
}

// Graph is the whole map.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
	Sites []Site `json:"sites"`
}

const (
	externalID   = "ext:gnc"
	externalName = "Jaringan GNC"
	noLocation   = "Tanpa lokasi"
)

// Build draws devices and their parent links. parents holds every parent the
// devices refer to, including ones outside sc. Those collapse into one
// external node, and nothing about them but "something is down" gets into the
// graph. multiTenant puts the tenant name in the site labels.
func Build(devices []store.Device, parents map[int64]store.Device, sc store.Scope, multiTenant bool) Graph {
	g := Graph{Nodes: []Node{}, Edges: []Edge{}, Sites: []Site{}}
	shown := map[int64]store.Device{}
	sites := map[string]bool{}
	for _, d := range devices {
		shown[d.ID] = d
		key := fmt.Sprintf("%d|%s", d.TenantID, d.Location)
		if !sites[key] {
			sites[key] = true
			label := d.Location
			if label == "" {
				label = noLocation
			}
			if multiTenant {
				label = d.TenantName + ", " + label
			}
			g.Sites = append(g.Sites, Site{Key: key, Label: label, TenantID: d.TenantID})
		}
		g.Nodes = append(g.Nodes, Node{ID: nodeID(d.ID), DeviceID: d.ID, Name: d.Hostname, IP: d.IP, Status: d.Status,
			Reason: d.StatusReason, Vendor: d.Vendor, Model: d.Model, TenantID: d.TenantID, TenantName: d.TenantName,
			Site: key, RTTms: d.ICMPRTTms})
	}

	ext := Node{ID: externalID, Name: externalName, External: true}
	var behindExt []store.Device
	for _, d := range devices {
		if d.ParentID == nil {
			continue
		}
		if p, ok := shown[*d.ParentID]; ok {
			g.Edges = append(g.Edges, parentEdge(fmt.Sprintf("p:%d:%d", d.ID, p.ID), nodeID(p.ID), p.Status, d))
			continue
		}
		p, ok := parents[*d.ParentID]
		if !ok || sc.Allows(p.TenantID) {
			continue // deleted meanwhile, or visible but not among devices
		}
		if p.Status == status.Down || p.Status == status.Unreachable {
			ext.Status = status.Down
		}
		behindExt = append(behindExt, d)
	}
	// Only now is the external node's status known for its edges.
	if len(behindExt) > 0 {
		g.Nodes = append(g.Nodes, ext)
		for _, d := range behindExt {
			g.Edges = append(g.Edges, parentEdge(fmt.Sprintf("p:%d:%s", d.ID, externalID), externalID, ext.Status, d))
		}
	}
	return g
}

func nodeID(deviceID int64) string { return fmt.Sprintf("d:%d", deviceID) }

func parentEdge(id, from, fromStatus string, child store.Device) Edge {
	e := Edge{ID: id, From: from, To: nodeID(child.ID), Kind: "parent", Status: "up"}
	if fromStatus == status.Down || child.Status == status.Down {
		e.Status = "down"
	}
	return e
}
