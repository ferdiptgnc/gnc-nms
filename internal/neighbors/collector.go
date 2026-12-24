package neighbors

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"

	"gncnms/internal/clients"
	"gncnms/internal/custompoll"
	"gncnms/internal/poller"
	"gncnms/internal/routeros"
	"gncnms/internal/snmpx"
	"gncnms/internal/status"
	"gncnms/internal/store"
)

const (
	lldpLocChassisOID = ".1.0.8802.1.1.2.1.3.2.0"

	firstRunDelay   = time.Minute
	defaultInterval = 30 * time.Minute
	defaultWorkers  = 4
	walkLimit       = 5000 // values read from one table
	maxNeighbors    = 512  // neighbours stored from one collection
	retention       = 7 * 24 * time.Hour
	dialTimeout     = 15 * time.Second
	deviceTimeout   = 2 * time.Minute // all of one device's reads
)

// Deps are what a Collector works with.
type Deps struct {
	Store      *store.Store
	DialSNMP   poller.DialFunc
	DialRouter clients.DialFunc
	Log        *slog.Logger     // nil means slog.Default()
	Now        func() time.Time // nil means time.Now
}

// Collector reads the neighbour tables of devices and stores what they show.
type Collector struct {
	d        Deps
	interval time.Duration
	workers  int
	// busy holds a *sync.Mutex per device ID, so that a run and CollectDevice
	// never read one device at the same time.
	busy sync.Map
}

// NewCollector builds a Collector. An interval or workers of 0 take the
// defaults, 30m and 4.
func NewCollector(d Deps, interval time.Duration, workers int) *Collector {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if interval <= 0 {
		interval = defaultInterval
	}
	if workers <= 0 {
		workers = defaultWorkers
	}
	return &Collector{d: d, interval: interval, workers: workers}
}

// Run collects every device a minute after start, then every interval, until
// ctx ends.
func (c *Collector) Run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(firstRunDelay):
	}
	t := time.NewTicker(c.interval)
	defer t.Stop()
	for {
		c.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOnce collects every enabled device, a few at a time, then deletes the
// rows not seen for seven days.
func (c *Collector) RunOnce(ctx context.Context) {
	devs, ix, err := c.index(ctx)
	if err != nil {
		if ctx.Err() == nil {
			c.d.Log.Error("neighbors: load devices", "err", err)
		}
		return
	}
	todo := make(chan int64)
	var wg sync.WaitGroup
	for range c.workers {
		wg.Go(func() {
			for id := range todo {
				if ctx.Err() != nil {
					continue // drain
				}
				if err := c.collect(ctx, id, ix); err != nil && ctx.Err() == nil {
					c.d.Log.Warn("neighbors: collect", "device", id, "err", err)
				}
			}
		})
	}
	for _, d := range devs {
		todo <- d.ID
	}
	close(todo)
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	// After the collections, so that a row seen again keeps its first_seen.
	if _, err := c.d.Store.Neighbors.Purge(ctx, c.d.Now().Add(-retention)); err != nil && ctx.Err() == nil {
		c.d.Log.Error("neighbors: purge", "err", err)
	}
}

// CollectDevice collects one device now. It does nothing for a device that is
// gone or not eligible. The error reports the tables that could not be read;
// what the others showed is stored all the same.
func (c *Collector) CollectDevice(ctx context.Context, deviceID int64) error {
	_, ix, err := c.index(ctx)
	if err != nil {
		return err
	}
	return c.collect(ctx, deviceID, ix)
}

// index reads the enabled devices and builds the matcher over them.
func (c *Collector) index(ctx context.Context) ([]store.Device, *Index, error) {
	devs, err := c.d.Store.Devices.AllActive(ctx)
	if err != nil {
		return nil, nil, err
	}
	ports, err := c.d.Store.Ports.All(ctx)
	if err != nil {
		return nil, nil, err
	}
	return devs, NewIndex(devs, ports), nil
}

// collection is what the tables of one device showed.
type collection struct {
	found  []Neighbor
	tables int     // tables tried
	errs   []error // one per table that failed
	cut    bool    // a table held more than was read
}

// table records the outcome of one table. A failed one adds no neighbours.
func (r *collection) table(name string, found []Neighbor, cut bool, err error) {
	r.tables++
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s: %w", name, err))
		return
	}
	r.found = append(r.found, found...)
	r.cut = r.cut || cut
}

func (c *Collector) collect(ctx context.Context, deviceID int64, ix *Index) error {
	m, _ := c.busy.LoadOrStore(deviceID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	// Read only now: while waiting for the lock the device may have changed.
	d, err := c.d.Store.Devices.ByID(ctx, deviceID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	useAPI := d.Vendor == "mikrotik" && d.APICredentialID != nil
	useSNMP := d.SNMPCredentialID != nil
	if d.Disabled || d.Status == status.Down || d.Status == status.Unreachable || !useSNMP && !useAPI {
		return nil
	}
	stored, err := c.d.Store.Ports.ListByDevice(ctx, store.Scope{All: true}, d.ID)
	if err != nil {
		return err
	}
	ports := make([]LocalPort, len(stored))
	portIDs := map[int]int64{} // by ifIndex
	for i, p := range stored {
		ports[i] = LocalPort{IfIndex: p.IfIndex, Name: p.Name, Descr: p.Descr, Alias: p.Alias, MAC: p.MAC}
		portIDs[p.IfIndex] = p.ID
	}

	at := c.d.Now()
	var res collection
	rctx, cancel := context.WithTimeout(ctx, deviceTimeout)
	defer cancel()
	if useSNMP {
		if err := c.readSNMP(rctx, d, ports, useAPI, &res); err != nil {
			return err
		}
	}
	if useAPI {
		found, err := c.readRouterOS(rctx, d, ports)
		if err == nil {
			// The router's list includes what it learned over LLDP, so it
			// replaces the rows read by SNMP, which can only be LLDP's.
			res.found = nil
		}
		res.table("RouterOS", found, false, err)
	}
	// A shutdown is not a failure of the device.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(res.errs) == res.tables {
		return errors.Join(res.errs...)
	}

	found, complete := merge(res.found), len(res.errs) == 0 && !res.cut
	if len(found) > maxNeighbors {
		c.d.Log.Warn("neighbors: list cut short", "device", d.ID, "neighbors", len(found), "kept", maxNeighbors)
		found, complete = found[:maxNeighbors], false
	} else if res.cut {
		c.d.Log.Warn("neighbors: table cut short", "device", d.ID, "limit", walkLimit)
	}
	rows := make([]store.NeighborRow, len(found))
	for i, n := range found {
		remoteID, remotePort, _ := ix.Match(n, d.TenantID, d.ID)
		rows[i] = store.NeighborRow{
			Protocol: n.Protocol, LocalPortID: nonZero(portIDs[n.LocalIfIndex]), LocalPortName: n.LocalPortName,
			RemoteChassisID: n.RemoteChassisID, RemoteSysName: n.RemoteSysName, RemotePort: n.RemotePort,
			RemotePortDescr: n.RemotePortDescr, RemoteMgmtIP: n.RemoteMgmtIP, RemotePlatform: n.RemotePlatform,
			RemoteDeviceID: nonZero(remoteID), RemotePortID: nonZero(remotePort),
		}
	}
	if err := c.d.Store.Neighbors.Save(ctx, d.ID, d.TenantID, rows, at, complete); err != nil {
		return fmt.Errorf("save neighbors: %w", err)
	}
	return errors.Join(res.errs...)
}

// merge joins the entries that would be stored in one row, which would
// otherwise overwrite each other. Each field takes its first non-empty value,
// and the entries keep their order. LLDP can list a neighbour twice, as a stale
// and a fresh entry.
func merge(found []Neighbor) []Neighbor {
	type key struct{ protocol, localPort, chassis, port string }
	at := map[key]int{}
	var out []Neighbor
	for _, n := range found {
		k := key{n.Protocol, n.LocalPortName, n.RemoteChassisID, n.RemotePort}
		i, ok := at[k]
		if !ok {
			at[k] = len(out)
			out = append(out, n)
			continue
		}
		m := &out[i]
		m.LocalIfIndex = cmp.Or(m.LocalIfIndex, n.LocalIfIndex)
		m.RemoteSysName = cmp.Or(m.RemoteSysName, n.RemoteSysName)
		m.RemotePortDescr = cmp.Or(m.RemotePortDescr, n.RemotePortDescr)
		m.RemoteMgmtIP = cmp.Or(m.RemoteMgmtIP, n.RemoteMgmtIP)
		m.RemotePlatform = cmp.Or(m.RemotePlatform, n.RemotePlatform)
	}
	return out
}

func nonZero(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

// readSNMP reads the device's SNMP neighbour tables into res, and stores its
// own LLDP chassis ID. The error is ours, not the device's: nothing is read.
func (c *Collector) readSNMP(ctx context.Context, d store.Device, ports []LocalPort, useAPI bool, res *collection) error {
	cl, err := custompoll.DialDevice(ctx, c.d.Store, c.d.DialSNMP, d)
	if err != nil {
		res.table("SNMP", nil, false, err)
		return nil
	}
	defer cl.Close()

	// The chassis ID is not a table: a device without one is not at fault.
	if got, err := cl.Get(ctx, lldpLocChassisOID); err == nil {
		if mac := FormatMAC(got[lldpLocChassisOID].Raw()); mac != "" {
			if err := c.d.Store.Devices.SetLLDPChassis(ctx, d.ID, mac); err != nil {
				return err
			}
		}
	}

	// The three LLDP tables make one: rows read without their address or local
	// port would be stored under other names.
	lldp, cut, err := walk(ctx, cl, lldpRem, lldpRemAddr, lldpLocPort)
	var found []Neighbor
	if err == nil {
		found = ParseLLDP(lldp[0], lldp[1], lldp[2], ports)
	}
	res.table("LLDP", found, cut, err)

	if d.Vendor == "cisco" {
		t, cut, err := walk(ctx, cl, cdpCache)
		found = nil
		if err == nil {
			found = ParseCDP(t[0], ports)
		}
		res.table("CDP", found, cut, err)
	}
	if d.Vendor == "mikrotik" && !useAPI {
		t, cut, err := walk(ctx, cl, mtxrNeighbor)
		found = nil
		if err == nil {
			found = ParseMikroTikSNMP(t[0], ports)
		}
		res.table("mtxrNeighborTable", found, cut, err)
	}
	return nil
}

// walk reads the tables at roots, stopping at the first that fails. cut reports
// that one of them held more than walkLimit values.
func walk(ctx context.Context, cl snmpx.Client, roots ...string) (tables [][]snmpx.PDU, cut bool, err error) {
	for _, root := range roots {
		pdus, truncated, err := cl.WalkLimit(ctx, root, walkLimit)
		if err != nil {
			return nil, false, err
		}
		tables, cut = append(tables, pdus), cut || truncated
	}
	return tables, cut, nil
}

// readRouterOS reads /ip/neighbor. The certificate is pinned as by the client
// collector: the first one seen is trusted.
func (c *Collector) readRouterOS(ctx context.Context, d store.Device, ports []LocalPort) ([]Neighbor, error) {
	cred, err := c.d.Store.APICredentials.Reveal(ctx, *d.APICredentialID)
	if err != nil {
		return nil, fmt.Errorf("kredensial API: %w", err)
	}
	r, fp, err := c.d.DialRouter(ctx, routeros.Config{
		Addr: net.JoinHostPort(d.IP, strconv.Itoa(cred.Port)),
		User: cred.User, Password: cred.Password,
		Plain: cred.TLSMode == store.TLSPlain,
		Pin:   d.APICertSHA256, Timeout: dialTimeout,
	})
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if d.APICertSHA256 == "" && fp != "" {
		if err := c.d.Store.Devices.SetAPIPin(ctx, d.ID, fp); err != nil {
			return nil, fmt.Errorf("simpan pin: %w", err)
		}
	}
	rows, err := r.Neighbors(ctx)
	if err != nil {
		return nil, err
	}
	return ParseRouterOS(rows, ports), nil
}
