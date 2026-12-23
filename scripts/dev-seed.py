#!/usr/bin/env python3
"""Seed demo data through the GNC NMS API (idempotent).

usage: dev-seed.py BASE_URL ADMIN_EMAIL ADMIN_PASSWORD SIM_IP x5

Creates tenant "PT Demo Nusantara" with the five snmpsim vendors (community
= vendor name) and tenant "CV Contoh Jaya" with one unreachable device, plus
a NOC user and one tenant viewer per customer, and switches on the ready-made rule
mikrotik.optical.weak, which fires on the simulated weak SFP. The simulated
MikroTik also gets the RouterOS API credential of the fake router
(cmd/fakerouteros), and a "Pool DHCP penuh" rule that fires on its guest pool.
The simulated devices get their parents (cisco-core-01 is the root) and
locations, and the CV Contoh Jaya router hangs under cisco-core-01, which only
a platform admin may set across customers.
"""
import http.cookiejar
import json
import sys
import time
import urllib.error
import urllib.request

VENDORS = ["cisco", "mikrotik", "ruijie", "fortigate", "aruba"]
LOCATIONS = ["DC Cyber Jakarta", "POP Bekasi", "POP Bekasi", "Kantor pusat", "Kantor pusat"]
# Each vendor's parent; cisco is the root and keeps none.
PARENTS = {"mikrotik": "cisco", "ruijie": "cisco", "fortigate": "cisco", "aruba": "fortigate"}
ROUTER_IP = "192.0.2.10"


class Client:
    def __init__(self, base):
        self.base = base.rstrip("/") + "/api/v1"
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

    def try_call(self, method, path, body=None):
        """Return (status, decoded body or error text)."""
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(self.base + path, data=data, method=method)
        if data is not None:
            req.add_header("Content-Type", "application/json")
        try:
            with self.opener.open(req, timeout=30) as r:
                raw = r.read()
                return r.status, (json.loads(raw) if raw else None)
        except urllib.error.HTTPError as e:
            return e.code, e.read().decode(errors="replace")

    def call(self, method, path, body=None):
        code, out = self.try_call(method, path, body)
        if code >= 400:
            raise SystemExit(f"{method} {path}: {code} {out}")
        return out


def ensure_tenant(c, tenants, name, slug):
    for t in tenants:
        if t["slug"] == slug:
            return t, False
    return c.call("POST", "/tenants", {"name": name, "slug": slug, "down_after": 3}), True


def ensure_template(c, tenant_id, key, legacy_name):
    """Switch on a ready-made rule once; a rule already made from it, even
    one switched off since, is left alone."""
    listed = c.call("GET", f"/rules/templates?tenant={tenant_id}")
    if any(t["key"] == key and t.get("rule_id") for t in listed):
        return
    # Older dev databases have the same rule made by hand.
    for r in c.call("GET", f"/rules?tenant={tenant_id}"):
        if r["kind"] == "poller_value" and r["name"] == legacy_name and not r.get("template"):
            c.call("DELETE", f"/rules/{r['id']}")
    # The pack poller matches by vendor, known only after the first poll of
    # a new device: retry while the rule is refused for that.
    for _ in range(60):
        code, out = c.try_call("PUT", f"/rules/templates/{key}", {"tenant_id": tenant_id, "enabled": True})
        if code == 200:
            print(f"  rule {legacy_name} ({key})")
            return
        if code != 400:
            break
        time.sleep(1)
    raise SystemExit(f"PUT /rules/templates/{key}: {code} {out}")


def ensure_router_api(c, tenant_id, ip):
    """Give the MikroTik simulator the fake router's API credential. The rule
    comes first, so that it sees the first collection."""
    if not any(r["name"] == "Pool DHCP penuh" for r in c.call("GET", f"/rules?tenant={tenant_id}")):
        c.call("POST", "/rules", {"tenant_id": tenant_id, "name": "Pool DHCP penuh", "kind": "dhcp_pool_usage", "params": {"threshold": 90, "for_seconds": 0}, "severity": "warning", "enabled": True})
        print("  rule Pool DHCP penuh")
    creds = c.call("GET", f"/api-credentials?tenant={tenant_id}")
    cred = next((x for x in creds if x["name"] == "Router tiruan"), None)
    if cred is None:
        cred = c.call("POST", "/api-credentials", {"tenant_id": tenant_id, "name": "Router tiruan", "kind": "routeros", "user": "gnc-nms", "password": "gnc-demo-api", "tls_mode": "tls_pinned", "port": 8729})
    for d in c.call("GET", f"/devices?tenant={tenant_id}"):
        if d["ip"] == ip and d["api_credential_id"] is None:
            c.call("PATCH", f"/devices/{d['id']}", {"api_credential_id": cred["id"]})
            print("  RouterOS API: mikrotik-edge-01 -> Router tiruan")


def ensure_placement(c, demo_id, other_id, ips):
    """Set the parents and locations of the demo devices; only differences are
    written. Devices are matched by address: a new one has no name before its
    first poll."""
    demo = {d["ip"]: d for d in c.call("GET", f"/devices?tenant={demo_id}")}
    by_vendor = {v: demo.get(ip) for v, ip in zip(VENDORS, ips)}
    wanted = []
    for vendor, loc in zip(VENDORS, LOCATIONS):
        parent = by_vendor.get(PARENTS.get(vendor))
        wanted.append((by_vendor[vendor], loc, parent))
    router = next((d for d in c.call("GET", f"/devices?tenant={other_id}") if d["ip"] == ROUTER_IP), None)
    wanted.append((router, "Cabang Bogor", by_vendor["cisco"]))
    for d, loc, parent in wanted:
        if d is None:
            continue
        change = {}
        if d["location"] != loc:
            change["location"] = loc
        if parent is not None and d["parent_id"] != parent["id"]:
            change["parent_id"] = parent["id"]
        if change:
            c.call("PATCH", f"/devices/{d['id']}", change)
            print(f"  placement: {d['hostname'] or d['ip']} {change}")


def main():
    base, email, password, *ips = sys.argv[1:]
    if len(ips) != len(VENDORS):
        raise SystemExit("need one simulator IP per vendor")
    c = Client(base)
    c.call("POST", "/auth/login", {"email": email, "password": password})
    tenants = c.call("GET", "/tenants")

    demo, new = ensure_tenant(c, tenants, "PT Demo Nusantara", "demo")
    if new:
        for vendor, ip, loc in zip(VENDORS, ips, LOCATIONS):
            cred = c.call("POST", "/credentials", {"tenant_id": demo["id"], "name": f"Simulator {vendor}", "version": "2c", "community": vendor})
            # Empty hostname: the device takes its sysName after the first poll.
            c.call("POST", "/devices", {"tenant_id": demo["id"], "ip": ip, "snmp_credential_id": cred["id"], "snmp_port": 1161, "location": loc, "tags": ["demo", vendor]})
        print(f"  tenant {demo['name']}: 5 simulated devices")

    other, new = ensure_tenant(c, tenants, "CV Contoh Jaya", "contoh")
    if new:
        # TEST-NET-1 never answers: shows a device going down after 3 cycles.
        c.call("POST", "/devices", {"tenant_id": other["id"], "ip": ROUTER_IP, "hostname": "router-cabang-bogor", "location": "Cabang Bogor"})
        print(f"  tenant {other['name']}: 1 unreachable device")

    # The builtin packs replaced the demo pollers older dev databases still have.
    legacy = {"demo.dhcp_leases", "demo.optical"}
    for r in c.call("GET", "/rules"):
        if r["kind"] == "poller_value" and r["params"].get("poller") in legacy:
            c.call("DELETE", f"/rules/{r['id']}")
    for p in c.call("GET", "/pollers"):
        if p["key"] in legacy:
            c.call("DELETE", f"/pollers/{p['id']}")
            print(f"  removed demo poller {p['key']}")
    ensure_template(c, demo["id"], "mikrotik.optical.weak", "Sinyal SFP lemah")
    ensure_router_api(c, demo["id"], ips[VENDORS.index("mikrotik")])
    ensure_placement(c, demo["id"], other["id"], ips)

    users = {u["email"] for u in c.call("GET", "/users")}
    if "noc@gnc.local" not in users:
        c.call("POST", "/users", {"email": "noc@gnc.local", "name": "NOC GNC", "password": "gnc-noc-123", "role": "noc", "assigned_tenants": [demo["id"], other["id"]]})
    if "viewer@demo.local" not in users:
        c.call("POST", "/users", {"email": "viewer@demo.local", "name": "Pemantau Demo", "password": "gnc-viewer-123", "role": "tenant_viewer", "tenant_id": demo["id"]})
    if "viewer@contoh.local" not in users:
        c.call("POST", "/users", {"email": "viewer@contoh.local", "name": "Pemantau Contoh", "password": "gnc-viewer-123", "role": "tenant_viewer", "tenant_id": other["id"]})
    print("  seed ok")


if __name__ == "__main__":
    main()
