package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"gncnms/internal/auth"
	"gncnms/internal/neighbors"
	"gncnms/internal/store"
)

const (
	dirOut = "out" // reported by this device
	dirIn  = "in"  // reported by another device about this one
)

// protocolOrder lists the neighbour protocols from most to least preferred.
var protocolOrder = []string{"lldp", "cdp", "mndp"}

// neighborView is one entry of a device's neighbour list, seen from that device.
type neighborView struct {
	ID                 int64     `json:"id"`
	Protocol           string    `json:"protocol"`
	Protocols          []string  `json:"protocols"`
	LocalPort          string    `json:"local_port"`
	LocalPortID        *int64    `json:"local_port_id"`
	RemoteName         string    `json:"remote_name"`
	RemoteDeviceID     *int64    `json:"remote_device_id"`
	RemoteOutsideScope bool      `json:"remote_outside_scope"`
	RemoteStatus       string    `json:"remote_status"`
	RemotePort         string    `json:"remote_port"`
	RemoteMgmtIP       string    `json:"remote_mgmt_ip"`
	RemotePlatform     string    `json:"remote_platform"`
	RemoteChassisID    string    `json:"remote_chassis_id"`
	LastSeen           time.Time `json:"last_seen"`
	Missing            bool      `json:"missing"`
	Direction          string    `json:"direction"`
	MonitorURL         string    `json:"monitor_url,omitempty"`

	// remoteKey identifies the neighbour when merging rows.
	remoteKey string
}

func (s *Server) deviceNeighbors(w http.ResponseWriter, r *http.Request) {
	d, ok := s.device(w, r)
	if !ok {
		return
	}
	out, err := s.neighborViews(r.Context(), principal(r), d)
	if err != nil {
		s.storeFail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, nonNil(out))
}

// neighborViews builds the neighbour list of d, a device in p's scope. Records
// of devices outside that scope are never read.
func (s *Server) neighborViews(ctx context.Context, p auth.Principal, d store.Device) ([]neighborView, error) {
	rows, err := s.Store.Neighbors.ForDevice(ctx, p.Scope, d.ID)
	if err != nil {
		return nil, err
	}
	ports, err := s.Store.Ports.ListByDevice(ctx, p.Scope, d.ID)
	if err != nil {
		return nil, err
	}
	portNames := map[int64]string{}
	for _, port := range ports {
		portNames[port.ID] = port.Name
	}
	// portName is the current name of a port of d, else the stored one.
	portName := func(id *int64, stored string) string {
		if id != nil && portNames[*id] != "" {
			return portNames[*id]
		}
		return stored
	}
	devices := map[int64]store.Device{}
	load := func(id int64) (store.Device, error) {
		if dev, ok := devices[id]; ok {
			return dev, nil
		}
		dev, err := s.Store.Devices.Get(ctx, p.Scope, id)
		if err == nil {
			devices[id] = dev
		}
		return dev, err
	}

	var views []neighborView
	for _, n := range rows {
		v := neighborView{ID: n.ID, Protocol: n.Protocol, LastSeen: n.LastSeen, Missing: n.Missing}
		switch {
		case n.DeviceID != d.ID:
			if reportedByUs(rows, d.ID, n) {
				continue
			}
			reporter, err := load(n.DeviceID)
			if err != nil {
				return nil, err
			}
			v.Direction = dirIn
			v.LocalPortID, v.LocalPort = n.RemotePortID, portName(n.RemotePortID, n.RemotePort)
			v.RemoteName, v.RemoteDeviceID, v.RemoteStatus = reporter.Hostname, &reporter.ID, reporter.Status
			v.RemotePort, v.RemoteMgmtIP = n.LocalPortName, reporter.IP
			v.RemotePlatform, v.RemoteChassisID = platformOf(reporter), reporter.LLDPChassisID
			v.remoteKey = fmt.Sprintf("device:%d", reporter.ID)
		default:
			v.Direction = dirOut
			v.LocalPortID, v.LocalPort = n.LocalPortID, portName(n.LocalPortID, n.LocalPortName)
			v.RemotePort, v.RemoteMgmtIP = n.RemotePort, n.RemoteMgmtIP
			v.remoteKey = remoteKey(n)
			switch {
			case n.RemoteDeviceID == nil:
				v.RemoteName = cmp.Or(n.RemoteSysName, n.RemoteChassisID, n.RemoteMgmtIP)
				v.RemotePlatform, v.RemoteChassisID = n.RemotePlatform, n.RemoteChassisID
				if auth.CanWrite(p, d.TenantID) {
					v.MonitorURL = monitorURL(n, d)
				}
			case !p.Scope.Allows(n.RemoteTenantID):
				// Only what d itself reported: nothing from our records.
				v.RemoteName = cmp.Or(n.RemoteSysName, n.RemoteChassisID)
				v.RemoteOutsideScope = true
			default:
				remote, err := load(*n.RemoteDeviceID)
				if err != nil {
					return nil, err
				}
				v.RemoteName, v.RemoteDeviceID, v.RemoteStatus = remote.Hostname, &remote.ID, remote.Status
				v.RemotePlatform = cmp.Or(n.RemotePlatform, platformOf(remote))
				v.RemoteChassisID = cmp.Or(n.RemoteChassisID, remote.LLDPChassisID)
			}
		}
		views = append(views, v)
	}
	views = mergeNeighbors(views)
	slices.SortFunc(views, func(a, b neighborView) int {
		return cmp.Or(
			cmp.Compare(b.Direction, a.Direction), // "out" before "in"
			naturalCompare(a.LocalPort, b.LocalPort),
			naturalCompare(a.RemoteName, b.RemoteName),
			cmp.Compare(a.ID, b.ID))
	})
	return views, nil
}

// reportedByUs reports whether device self has its own row for the link that in,
// a row of another device, describes: to that device, on the same port when
// both ports are known.
func reportedByUs(rows []store.Neighbor, self int64, in store.Neighbor) bool {
	return slices.ContainsFunc(rows, func(own store.Neighbor) bool {
		if own.DeviceID != self || own.RemoteDeviceID == nil || *own.RemoteDeviceID != in.DeviceID {
			return false
		}
		return own.LocalPortID == nil || in.RemotePortID == nil || *own.LocalPortID == *in.RemotePortID
	})
}

// remoteKey identifies the neighbour of a row, or is "" when the row says
// nothing that does.
func remoteKey(n store.Neighbor) string {
	switch {
	case n.RemoteDeviceID != nil:
		return fmt.Sprintf("device:%d", *n.RemoteDeviceID)
	case n.RemoteChassisID != "":
		return "chassis:" + n.RemoteChassisID
	case n.RemoteMgmtIP != "":
		return "ip:" + n.RemoteMgmtIP
	}
	if name := neighbors.NormalizeName(n.RemoteSysName); name != "" {
		return "name:" + name
	}
	return ""
}

// mergeNeighbors joins the entries of one direction that share the local port
// and the neighbour. The newest one supplies the fields, then the preferred
// protocol.
func mergeNeighbors(views []neighborView) []neighborView {
	slices.SortStableFunc(views, func(a, b neighborView) int {
		return cmp.Or(
			b.LastSeen.Compare(a.LastSeen),
			cmp.Compare(slices.Index(protocolOrder, a.Protocol), slices.Index(protocolOrder, b.Protocol)),
			cmp.Compare(a.ID, b.ID))
	})
	var out []neighborView
	at := map[string]int{} // merge key to index in out
	for _, v := range views {
		port := "name:" + strings.ToLower(v.LocalPort)
		if v.LocalPortID != nil {
			port = fmt.Sprintf("id:%d", *v.LocalPortID)
		}
		key := v.Direction + "|" + port + "|" + v.remoteKey
		i, ok := at[key]
		if !ok || v.remoteKey == "" {
			at[key] = len(out)
			v.Protocols = []string{v.Protocol}
			out = append(out, v)
			continue
		}
		out[i].Missing = out[i].Missing && v.Missing
		if !slices.Contains(out[i].Protocols, v.Protocol) {
			out[i].Protocols = append(out[i].Protocols, v.Protocol)
		}
	}
	for _, v := range out {
		slices.SortFunc(v.Protocols, func(a, b string) int {
			return cmp.Compare(slices.Index(protocolOrder, a), slices.Index(protocolOrder, b))
		})
	}
	return out
}

func platformOf(d store.Device) string {
	return strings.TrimSpace(d.Vendor + " " + d.Model)
}

// monitorURL opens the add-device form filled in for an unmatched neighbour of d.
func monitorURL(n store.Neighbor, d store.Device) string {
	var q []string
	add := func(key, value string) {
		if value != "" {
			q = append(q, key+"="+url.QueryEscape(value))
		}
	}
	add("ip", n.RemoteMgmtIP)
	add("hostname", neighbors.NormalizeName(n.RemoteSysName))
	add("tenant", fmt.Sprint(d.TenantID))
	add("parent", fmt.Sprint(d.ID))
	return "/devices/new?" + strings.Join(q, "&")
}

// naturalCompare orders strings with their digit runs compared as numbers, so
// that ether2 comes before ether10.
func naturalCompare(a, b string) int {
	digits := func(s string) int {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	x, y := a, b
	for x != "" && y != "" {
		i, j := digits(x), digits(y)
		if i > 0 && j > 0 {
			m, n := strings.TrimLeft(x[:i], "0"), strings.TrimLeft(y[:j], "0")
			if c := cmp.Or(cmp.Compare(len(m), len(n)), cmp.Compare(m, n)); c != 0 {
				return c
			}
			x, y = x[i:], y[j:]
			continue
		}
		if x[0] != y[0] {
			return cmp.Compare(x[0], y[0])
		}
		x, y = x[1:], y[1:]
	}
	return cmp.Or(cmp.Compare(len(x), len(y)), cmp.Compare(a, b))
}
