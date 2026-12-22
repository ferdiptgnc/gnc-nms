package clients

import (
	"context"
	"net/netip"

	"gncnms/internal/custompoll"
	"gncnms/internal/store"
)

// Feed stores the clients listed by a run of a poller that has feeds_clients,
// which names the source. Runs of other pollers are ignored. A failed run is
// recorded on the source and leaves the stored clients as they were.
func Feed(ctx context.Context, st *store.Store, o custompoll.Outcome) error {
	source := o.Poller.Definition.FeedsClients
	if source == "" {
		return nil
	}
	d := o.Device
	if o.Result.Err != nil {
		return st.Clients.Failed(ctx, d.TenantID, d.ID, source, clean(o.Result.Err.Error()), o.At)
	}
	var seen []store.ClientSeen
	for _, row := range o.Result.Rows {
		if c, ok := seenRow(o.Poller.Definition.Fields, row.Values); ok {
			seen = append(seen, c)
		}
	}
	return st.Clients.Sync(ctx, store.ClientSync{TenantID: d.TenantID, DeviceID: d.ID,
		Source: source, Seen: seen, At: o.At, Complete: !o.Result.Truncated})
}

// seenRow maps one poller row to a client; false when it has no usable MAC.
// The name is the user, else the radio. Fields not used for those, and not
// hidden, become the detail.
func seenRow(fields []store.PollerField, values map[string]any) (store.ClientSeen, bool) {
	text := func(name string) string {
		s, _ := values[name].(string)
		return clean(s)
	}
	mac, ok := NormalizeMAC(text("mac"))
	if !ok {
		return store.ClientSeen{}, false
	}
	c := store.ClientSeen{MAC: mac, Detail: map[string]any{}}
	if ip, err := netip.ParseAddr(text("ip")); err == nil {
		c.IP = ip.WithZone("").String()
	}
	nameField := "user"
	if text(nameField) == "" {
		nameField = "radio"
	}
	c.Name = text(nameField)
	for _, f := range fields {
		v := values[f.Name]
		if v == nil || f.Hidden || f.Name == "mac" || f.Name == "ip" || f.Name == nameField {
			continue
		}
		if s, ok := v.(string); ok {
			v = clean(s)
		}
		c.Detail[f.Name] = v
	}
	return c, true
}
