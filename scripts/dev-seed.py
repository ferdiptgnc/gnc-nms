#!/usr/bin/env python3
"""Seed demo data through the GNC NMS API (idempotent).

usage: dev-seed.py BASE_URL ADMIN_EMAIL ADMIN_PASSWORD SIM_IP x5

Creates tenant "PT Demo Nusantara" with the five snmpsim vendors (community
= vendor name) and tenant "CV Contoh Jaya" with one unreachable device, plus
a NOC user and a tenant viewer, and a poller_value rule on the builtin
mikrotik.optical poller that fires on the simulated weak SFP.
"""
import http.cookiejar
import json
import sys
import urllib.error
import urllib.request

VENDORS = ["cisco", "mikrotik", "ruijie", "fortigate", "aruba"]
LOCATIONS = ["DC Cyber Jakarta", "POP Bekasi", "POP Bekasi", "Kantor pusat", "Kantor pusat"]


class Client:
    def __init__(self, base):
        self.base = base.rstrip("/") + "/api/v1"
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

    def call(self, method, path, body=None):
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(self.base + path, data=data, method=method)
        if data is not None:
            req.add_header("Content-Type", "application/json")
        try:
            with self.opener.open(req, timeout=30) as r:
                raw = r.read()
                return json.loads(raw) if raw else None
        except urllib.error.HTTPError as e:
            raise SystemExit(f"{method} {path}: {e.code} {e.read().decode(errors='replace')}")


def ensure_tenant(c, tenants, name, slug):
    for t in tenants:
        if t["slug"] == slug:
            return t, False
    return c.call("POST", "/tenants", {"name": name, "slug": slug, "down_after": 3}), True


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
        c.call("POST", "/devices", {"tenant_id": other["id"], "ip": "192.0.2.10", "hostname": "router-cabang-bogor", "location": "Cabang Bogor"})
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
    rules = c.call("GET", "/rules")
    if not any(r["tenant_id"] == demo["id"] and r["kind"] == "poller_value" for r in rules):
        c.call("POST", "/rules", {"tenant_id": demo["id"], "name": "Sinyal SFP lemah", "kind": "poller_value",
                                  "severity": "warning", "enabled": True,
                                  "params": {"poller": "mikrotik.optical", "field": "rx_dbm", "op": "<",
                                             "threshold": -25, "for_seconds": 0}})
        print("  rule Sinyal SFP lemah")

    users = {u["email"] for u in c.call("GET", "/users")}
    if "noc@gnc.local" not in users:
        c.call("POST", "/users", {"email": "noc@gnc.local", "name": "NOC GNC", "password": "gnc-noc-123", "role": "noc", "assigned_tenants": [demo["id"], other["id"]]})
    if "viewer@demo.local" not in users:
        c.call("POST", "/users", {"email": "viewer@demo.local", "name": "Pemantau Demo", "password": "gnc-viewer-123", "role": "tenant_viewer", "tenant_id": demo["id"]})
    print("  seed ok")


if __name__ == "__main__":
    main()
