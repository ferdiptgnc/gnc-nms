#!/usr/bin/env python3
"""Write 30 days of rising demo metrics, for the capacity forecast (idempotent).

usage: dev-metrics.py BASE_URL ADMIN_EMAIL ADMIN_PASSWORD VM_URL

For the development stack only: scripts/dev-stack.sh runs it after the seed.
The demo devices are polled live into the same series, so every synthetic sample
is older than the series' first live one:

- pool-tamu of mikrotik-edge-01 climbs from 60% to 90% used;
- sfp-sfpplus1 of mikrotik-edge-01 has a daily traffic peak that climbs from 40%
  to 66% of the link speed;
- the memory of cisco-core-01 climbs 0.8 points a day up to its live reading.

A marker sample, gnc_dev_history{kind="forecast"}, is written last; once it
exists nothing is written again. Then a forecast run is requested and the script
waits until GET /forecasts lists the pool.
"""
import datetime
import http.cookiejar
import json
import math
import sys
import time
import urllib.parse
import urllib.request
import zoneinfo

DAYS = 30  # 29 complete local days, then today
COUNTER_STEP = 300  # seconds; rate(...[5m]) needs samples this close
POOL_FROM, POOL_TO = 60.0, 90.0  # % of the pool; the live pool is 90.9% used
PEAK_FROM, PEAK_TO = 40.0, 66.0  # % of the link speed, oldest day and yesterday
OUT_SHARE = 0.35  # outbound traffic as a share of inbound
MEM_PER_DAY = 0.8  # points of memory a day
LIVE_WAIT = 90  # seconds to wait for the first live samples
RUN_WAIT = 60  # seconds to wait for the forecasts
MARKER = 'gnc_dev_history{kind="forecast"}'


class Client:
    def __init__(self, base):
        self.base = base.rstrip("/") + "/api/v1"
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

    def call(self, method, path, body=None):
        data = None if body is None else json.dumps(body).encode()
        req = urllib.request.Request(self.base + path, data=data, method=method)
        if data is not None:
            req.add_header("Content-Type", "application/json")
        with self.opener.open(req, timeout=30) as r:
            raw = r.read()
            return json.loads(raw) if raw else None


class VM:
    def __init__(self, base):
        self.base = base.rstrip("/")

    def post(self, path, body=b""):
        with urllib.request.urlopen(urllib.request.Request(self.base + path, data=body, method="POST"), timeout=60) as r:
            r.read()

    def flush(self):
        """Make the samples just written visible to queries."""
        self.post("/internal/force_flush")

    def first(self, selector):
        """The oldest sample of the matching series as (seconds, value, labels),
        or None."""
        query = urllib.parse.urlencode({"match[]": selector, "start": int(time.time()) - 400 * 86400})
        with urllib.request.urlopen(f"{self.base}/api/v1/export?{query}", timeout=60) as r:
            lines = r.read().decode().splitlines()
        oldest = None
        for line in lines:
            series = json.loads(line)
            for ms, value in zip(series["timestamps"], series["values"]):
                if oldest is None or ms / 1000 < oldest[0]:
                    oldest = (ms / 1000, float(value), series["metric"])
        return oldest

    def write(self, lines):
        for i in range(0, len(lines), 5000):
            self.post("/api/v1/import/prometheus", "".join(lines[i:i + 5000]).encode())


def line(name, labels, value, ts):
    inner = ",".join(f"{k}={json.dumps(v)}" for k, v in labels.items())
    return f"{name}{{{inner}}} {value} {int(ts * 1000)}\n"


def hourly(start, end):
    t = start
    while t < end:
        yield t
        t += 3600


def pool_samples(labels, start, end):
    """A straight climb from POOL_FROM at start to POOL_TO at end."""
    return [line("gnc_dhcp_pool_used_percent", labels,
                 round(POOL_FROM + (POOL_TO - POOL_FROM) * (t - start) / (end - start), 3), t)
            for t in hourly(start, end)]


def memory_samples(labels, start, end, live):
    """A slow climb that arrives at the live reading."""
    return [line("gnc_mem_used_percent", labels, round(max(1.0, live - MEM_PER_DAY * (end - t) / 86400), 3), t)
            for t in hourly(start, end)]


def peak_percent(day):
    """The traffic peak of day 0 (29 days ago) to 29 (today), % of the speed."""
    return PEAK_FROM + (PEAK_TO - PEAK_FROM) * day / (DAYS - 2)


def counter_samples(name, labels, midnight, start, end, speed, share, last):
    """An octet counter that ends at last, COUNTER_STEP before end, and never
    decreases. It is built backwards: the live counter started near zero, so the
    older values are negative, which rate() does not care about."""
    out, value, t = [], last, end - COUNTER_STEP
    today = datetime.datetime.fromtimestamp(midnight.timestamp(), midnight.tzinfo).date()
    while t >= start:
        out.append(line(name, labels, int(value), t))
        at = datetime.datetime.fromtimestamp(t, midnight.tzinfo)
        hour = at.hour + at.minute / 60
        # Office traffic: quiet at night, the peak at 14:00.
        shape = 0.25 + 0.75 * math.exp(-(((hour - 14) / 4) ** 2))
        bps = speed * share * peak_percent(DAYS - 1 - (today - at.date()).days) / 100 * shape
        value -= bps / 8 * COUNTER_STEP
        t -= COUNTER_STEP
    return out


def wait_for(what, seconds, probe):
    """probe() until it returns something, or None after seconds."""
    deadline = time.time() + seconds
    while True:
        got = probe()
        if got:
            return got
        if time.time() > deadline:
            print(f"  dev-metrics: still no {what} after {seconds} s")
            return None
        time.sleep(2)


def generate(c, vm):
    demo = next(t for t in c.call("GET", "/tenants") if t["slug"] == "demo")
    devices = {d["hostname"]: d for d in c.call("GET", f"/devices?tenant={demo['id']}")}
    router, core = devices["mikrotik-edge-01"], devices["cisco-core-01"]
    port = wait_for("port sfp-sfpplus1", LIVE_WAIT, lambda: next(
        (p for p in c.call("GET", f"/devices/{router['id']}/ports") if p["name"] == "sfp-sfpplus1" and p["speed_bps"] > 0), None))
    if port is None:
        raise SystemExit("dev-metrics: mikrotik-edge-01 has not been polled; run scripts/dev-stack.sh again")

    tenant = str(demo["id"])
    pool = {"tenant": tenant, "device": str(router["id"]), "pool": "pool-tamu"}
    traffic = {"tenant": tenant, "device": str(router["id"]), "ifindex": str(port["if_index"])}
    memory = {"tenant": tenant, "device": str(core["id"])}

    def selector(name, labels):
        return name + "{" + ",".join(f"{k}={json.dumps(v)}" for k, v in labels.items()) + "}"

    def live(name, labels):
        def probe():
            vm.flush()
            return vm.first(selector(name, labels))
        return wait_for(f"live {name}", LIVE_WAIT, probe)

    live_pool = live("gnc_dhcp_pool_used_percent", pool)
    live_mem = live("gnc_mem_used_percent", memory)
    live_in = live("gnc_if_in_octets_total", traffic)
    live_out = live("gnc_if_out_octets_total", traffic)

    zone = zoneinfo.ZoneInfo(c.call("GET", "/forecasts")["timezone"])
    now = time.time()
    midnight = datetime.datetime.fromtimestamp(now, zone).replace(hour=0, minute=0, second=0, microsecond=0)
    start = (midnight - datetime.timedelta(days=DAYS - 1)).timestamp()
    # A series without live data ends just before now.
    end = lambda first: first[0] - 1 if first else now - 60

    lines = pool_samples(pool, start, end(live_pool))
    # The series must carry the labels of the live one.
    memory.update({k: live_mem[2][k] for k in ("sensor", "descr")} if live_mem else {"sensor": "1", "descr": "Processor"})
    lines += memory_samples(memory, start, end(live_mem), live_mem[1] if live_mem else 25.0)
    for name, first, share in (("gnc_if_in_octets_total", live_in, 1.0), ("gnc_if_out_octets_total", live_out, OUT_SHARE)):
        lines += counter_samples(name, traffic, midnight, start, end(first), port["speed_bps"], share,
                                 first[1] if first else 0)
    vm.write(lines)
    vm.write([line("gnc_dev_history", {"kind": "forecast"}, 1, time.time())])
    vm.flush()
    print(f"  dev-metrics: {len(lines)} synthetic samples written")


def forecast(c):
    """Ask for a run until the pool is listed."""
    deadline = time.time() + RUN_WAIT
    while time.time() < deadline:
        c.call("POST", "/forecasts/run")
        for _ in range(5):
            time.sleep(2)
            items = c.call("GET", "/forecasts?limit=1000")["items"]
            if any(f["kind"] == "pool" and f["label"] == "pool-tamu" for f in items):
                print(f"  dev-metrics: {len(items)} forecasts")
                return
    print(f"  dev-metrics: TIMEOUT, GET /forecasts does not list pool-tamu after {RUN_WAIT} s. "
          "A dev stack that already had days of live data cannot take the demo history: "
          "stop the stack, delete .dev/vm and start again.")


def main():
    base, email, password, vm_url = sys.argv[1:]
    vm = VM(vm_url)
    if vm.first(MARKER):
        print("  dev-metrics: demo history already written, nothing to do")
        return
    c = Client(base)
    c.call("POST", "/auth/login", {"email": email, "password": password})
    generate(c, vm)
    forecast(c)


if __name__ == "__main__":
    main()
