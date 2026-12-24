#!/usr/bin/env python3
"""Generate snmpsim .snmprec files for the five demo/test vendors.

Each file is served by snmpsim with community = file basename.
Counters use snmpsim's `numeric` variation so traffic graphs move.
Run: python3 scripts/gen-snmprec.py testdata/snmprec

Rows of the vendor poller packs live as ready .snmprec lines in
scripts/snmprec-extra/<vendor>.snmprec and are merged into the output, so
edit those (or this script), never testdata/snmprec.
"""
import os
import sys

SYS = ".1.3.6.1.2.1.1"
IF = ".1.3.6.1.2.1.2.2.1"
IFX = ".1.3.6.1.2.1.31.1.1.1"
ENT = ".1.3.6.1.2.1.47.1.1.1.1"
HR_PROC = ".1.3.6.1.2.1.25.3.3.1.2"
HR_STO = ".1.3.6.1.2.1.25.2.3.1"
HR_RAM = ".1.3.6.1.2.1.25.2.1.2"
OPT = ".1.3.6.1.4.1.14988.1.1.19.1.1"  # MIKROTIK-MIB mtxrOpticalEntry
LLDP = ".1.0.8802.1.1.2.1"  # LLDP-MIB lldpObjects
CDP = ".1.3.6.1.4.1.9.9.23.1.2.1.1"  # CISCO-CDP-MIB cdpCacheEntry
MTNB = ".1.3.6.1.4.1.14988.1.1.11.1.1"  # MIKROTIK-MIB mtxrNeighborEntry

INT, STR, OID, IPADDR, C32, G32, TT, C64 = "2", "4", "6", "64", "65", "66", "67", "70"


def rec(oid, tag, value):
    return (oid.lstrip("."), tag, str(value))


def counter(oid, tag, rate, initial):
    # numeric variation: value = initial + rate * seconds since start
    return (oid.lstrip("."), tag + ":numeric", f"rate={rate},initial={initial}")


def wave(oid, tag, base, amp):
    # gauge oscillating around base (period ~10 min); snmpsim clamps at
    # min (default 0) and adds initial (default min) to the value, so
    # negative waves set their own floor and initial=0
    floor = f",min={base - amp},initial=0" if base - amp < 0 else ""
    return (oid.lstrip("."), tag + ":numeric",
            f"function=sin,rate=0.01,scale={amp},offset={base}{floor}")


def system(descr, objid, name, uptime_ticks):
    return [
        rec(SYS + ".1.0", STR, descr),
        rec(SYS + ".2.0", OID, objid.lstrip(".")),
        (SYS.lstrip(".") + ".3.0", TT + ":numeric", f"rate=100,initial={uptime_ticks}"),
        rec(SYS + ".4.0", STR, "noc@gnc.example"),
        rec(SYS + ".5.0", STR, name),
        rec(SYS + ".6.0", STR, "GNC Lab, Jakarta"),
    ]


# The demo devices: the third octet group of their MAC addresses, their
# sysName, what they call their platform, the address scripts/dev-stack.sh
# serves them on (SIM_IPS) and the names of their ports by ifIndex.
DEVICES = {
    "cisco": (1, "cisco-core-01", "cisco C9300-48P", "127.0.0.11",
              ["Te1/1/1", "Gi1/0/1", "Gi1/0/2", "Gi1/0/3"]),
    "mikrotik": (2, "mikrotik-edge-01", "MikroTik", "127.0.0.12",
                 ["sfp-sfpplus1", "ether1", "ether2", "ether3"]),
    "ruijie": (3, "ruijie-dist-01", "Ruijie S5750C-28GT4XS-H", "127.0.0.13",
               ["TenGigabitEthernet 0/25", "GigabitEthernet 0/1",
                "GigabitEthernet 0/2", "GigabitEthernet 0/3"]),
    "fortigate": (4, "fortigate-hq-01", "FortiGate-100F", "127.0.0.14",
                  ["port1", "port2", "dmz", "wan2"]),
    "aruba": (5, "aruba-ap-lobby", "AP-515", "127.0.0.15",
              ["bond0", "eth0", "wifi0", "wifi1"]),
}
# Devices that name their ports by MAC address in LLDP, as many APs do.
PORT_ID_BY_MAC = {"aruba"}
# The cabling between them, as (device, ifIndex) pairs.
CABLES = [
    (("cisco", 1), ("mikrotik", 1)),
    (("cisco", 2), ("ruijie", 2)),
    (("cisco", 3), ("fortigate", 1)),
    (("fortigate", 2), ("aruba", 1)),
]
# A neighbour of mikrotik ether2 that nobody monitors. The fake router of the
# dev stack lists it too (internal/routeros/routerostest/demo.go).
AP = {"name": "ap-gudang-02", "platform": "MikroTik", "ip": "10.20.0.50",
      "mac": "001a2b630001", "port": "ether1"}


def mac(dev, ifindex):
    """Hex MAC of a port; ifIndex 0 is the chassis (base) address."""
    return "001a2b%02x00%02x" % (DEVICES[dev][0], ifindex)


def hexip(ip):
    return "".join("%02x" % int(p) for p in ip.split("."))


def remote(dev, ifindex):
    """What (dev, ifindex) says about itself to the device cabled to it."""
    _, name, platform, ip, names = DEVICES[dev]
    port = names[ifindex - 1]
    subtype, port_id = (3, mac(dev, ifindex)) if dev in PORT_ID_BY_MAC else (5, port)
    return {"name": name, "platform": platform, "ip": ip, "chassis": mac(dev, 0),
            "mac": mac(dev, ifindex), "port": port, "port_subtype": subtype, "port_id": port_id}


def neighbours(dev):
    """(local ifIndex, remote end) of everything cabled to dev."""
    out = []
    for a, b in CABLES:
        for here, there in ((a, b), (b, a)):
            if here[0] == dev:
                out.append((here[1], remote(*there)))
    if dev == "mikrotik":
        out.append((3, dict(AP, chassis=AP["mac"], port_subtype=5, port_id=AP["port"])))
    return sorted(out, key=lambda n: n[0])


def lldp(dev):
    """lldpLocChassisId, lldpLocPortTable, lldpRemTable and
    lldpRemManAddrTable; localPortNum is the ifIndex."""
    out = [rec(LLDP + ".3.1.0", INT, 4), rec(LLDP + ".3.2.0", STR + "x", mac(dev, 0))]
    for i, name in enumerate(DEVICES[dev][4], 1):
        loc = LLDP + ".3.7.1"
        by_mac = dev in PORT_ID_BY_MAC
        out += [
            rec(f"{loc}.2.{i}", INT, 3 if by_mac else 5),
            rec(f"{loc}.3.{i}", STR + "x" if by_mac else STR, mac(dev, i) if by_mac else name),
            rec(f"{loc}.4.{i}", STR, name),
        ]
    for i, n in neighbours(dev):
        rem, idx = LLDP + ".4.1.1", f"0.{i}.1"
        by_mac = n["port_subtype"] == 3
        out += [
            rec(f"{rem}.4.{idx}", INT, 4),
            rec(f"{rem}.5.{idx}", STR + "x", n["chassis"]),
            rec(f"{rem}.6.{idx}", INT, n["port_subtype"]),
            rec(f"{rem}.7.{idx}", STR + "x" if by_mac else STR, n["port_id"]),
            rec(f"{rem}.8.{idx}", STR, n["port"]),
            rec(f"{rem}.9.{idx}", STR, n["name"]),
            rec(f"{LLDP}.4.2.1.3.{idx}.1.4.{n['ip']}", INT, 2),
        ]
    return out


def cdp(dev, ifindex):
    """A cdpCacheTable row for the neighbour on that port."""
    n = dict(neighbours(dev))[ifindex]
    idx = f"{ifindex}.1"
    return [
        rec(f"{CDP}.3.{idx}", INT, 1),
        rec(f"{CDP}.4.{idx}", STR + "x", hexip(n["ip"])),
        rec(f"{CDP}.6.{idx}", STR, n["name"]),
        rec(f"{CDP}.7.{idx}", STR, n["port"]),
        rec(f"{CDP}.8.{idx}", STR, n["platform"]),
    ]


def mtxr_neighbours(dev):
    out = []
    for row, (i, n) in enumerate(neighbours(dev), 1):
        out += [
            rec(f"{MTNB}.2.{row}", IPADDR, n["ip"]),
            rec(f"{MTNB}.3.{row}", STR + "x", n["mac"]),
            rec(f"{MTNB}.5.{row}", STR, n["platform"]),
            rec(f"{MTNB}.6.{row}", STR, n["name"]),
            rec(f"{MTNB}.8.{row}", INT, i),
        ]
    return out


def interfaces(dev, ports):
    """ports: list of (index, name, alias, speed_mbps, oper_up, in_rate, out_rate)."""
    out = []
    for idx, name, alias, mbps, up, rin, rout in ports:
        speed32 = min(mbps * 1_000_000, 4294967295)
        oper = 1 if up else 2
        out += [
            rec(f"{IF}.1.{idx}", INT, idx),
            rec(f"{IF}.2.{idx}", STR, name),
            rec(f"{IF}.3.{idx}", INT, 6),
            rec(f"{IF}.4.{idx}", INT, 1500),
            rec(f"{IF}.5.{idx}", G32, speed32),
            rec(f"{IF}.6.{idx}", STR + "x", mac(dev, idx)),
            rec(f"{IF}.7.{idx}", INT, 1),
            rec(f"{IF}.8.{idx}", INT, oper),
            counter(f"{IF}.10.{idx}", C32, rin if up else 0, 1000),
            rec(f"{IF}.14.{idx}", C32, 0),
            counter(f"{IF}.16.{idx}", C32, rout if up else 0, 1000),
            rec(f"{IF}.20.{idx}", C32, 0),
            rec(f"{IFX}.1.{idx}", STR, name),
            counter(f"{IFX}.6.{idx}", C64, rin if up else 0, 1000),
            counter(f"{IFX}.10.{idx}", C64, rout if up else 0, 1000),
            rec(f"{IFX}.15.{idx}", G32, mbps),
            rec(f"{IFX}.18.{idx}", STR, alias),
        ]
    return out


def entity(model, serial, swrev=""):
    out = [rec(f"{ENT}.11.1", STR, serial), rec(f"{ENT}.13.1", STR, model)]
    if swrev:
        out.append(rec(f"{ENT}.10.1", STR, swrev))
    return out


def host(cpu_base, mem_size, mem_used):
    return [
        wave(f"{HR_PROC}.1", INT, cpu_base, 5),
        rec(f"{HR_STO}.2.65536", OID, HR_RAM.lstrip(".")),
        rec(f"{HR_STO}.3.65536", STR, "main memory"),
        rec(f"{HR_STO}.5.65536", INT, mem_size),
        rec(f"{HR_STO}.6.65536", INT, mem_used),
    ]


def ports(dev):
    # 4 ports: uplink busy, access moderate, one idle, one down
    rates = [(4_000_000, 1_500_000), (600_000, 250_000), (20_000, 15_000), (0, 0)]
    out = []
    for i, n in enumerate(DEVICES[dev][4]):
        rin, rout = rates[i]
        out.append((i + 1, n, ["Uplink ke Core", "Pelanggan A", "Server", "Cadangan"][i],
                    10000 if i == 0 else 1000, i != 3, rin, rout))
    return out


VENDORS = {
    "cisco": system(
        "Cisco IOS Software [Amsterdam], Catalyst L3 Switch Software (CAT9K_IOSXE), "
        "Version 17.3.4, RELEASE SOFTWARE (fc3) IOS XE",
        ".1.3.6.1.4.1.9.1.2494", "cisco-core-01", 864000)
    + interfaces("cisco", ports("cisco")) + lldp("cisco")
    + cdp("cisco", 2)
    + entity("C9300-48P", "FOC2233X0AB", "17.3.4")
    + [
        wave(".1.3.6.1.4.1.9.9.109.1.1.1.1.8.1", G32, 18, 6),
        rec(".1.3.6.1.4.1.9.9.48.1.1.1.2.1", STR, "Processor"),
        rec(".1.3.6.1.4.1.9.9.48.1.1.1.5.1", G32, 412_000_000),
        rec(".1.3.6.1.4.1.9.9.48.1.1.1.6.1", G32, 1_210_000_000),
        rec(".1.3.6.1.4.1.9.9.13.1.3.1.2.1", STR, "Inlet"),
        wave(".1.3.6.1.4.1.9.9.13.1.3.1.3.1", G32, 34, 2),
    ],
    "mikrotik": system("RouterOS CCR2004-16G-2S+", ".1.3.6.1.4.1.14988.1",
                       "mikrotik-edge-01", 1_728_000)
    + interfaces("mikrotik", ports("mikrotik")) + lldp("mikrotik")
    + mtxr_neighbours("mikrotik")
    + host(9, 4_194_304, 1_048_576)
    + [
        rec(".1.3.6.1.4.1.14988.1.1.3.100.1.2.13", STR, "voltage"),
        rec(".1.3.6.1.4.1.14988.1.1.3.100.1.2.7001", STR, "cpu-temperature"),
        rec(".1.3.6.1.4.1.14988.1.1.3.100.1.3.13", G32, 241),
        wave(".1.3.6.1.4.1.14988.1.1.3.100.1.3.7001", G32, 47, 3),
        rec(".1.3.6.1.4.1.14988.1.1.3.100.1.4.13", INT, 3),
        rec(".1.3.6.1.4.1.14988.1.1.3.100.1.4.7001", INT, 1),
        rec(".1.3.6.1.4.1.14988.1.1.4.4.0", STR, "7.14.3"),
        rec(".1.3.6.1.4.1.14988.1.1.7.3.0", STR, "HE108XXXXXX"),
        rec(".1.3.6.1.4.1.14988.1.1.7.9.0", STR, "CCR2004-16G-2S+"),
        # custom poller demo: mtxrDHCPLeaseCount and mtxrOpticalTable
        rec(".1.3.6.1.4.1.14988.1.1.6.1.0", G32, 17),
        rec(OPT + ".2.1", STR, "sfp-sfpplus1"),
        rec(OPT + ".2.2", STR, "sfp-sfpplus2"),
        wave(OPT + ".6.1", INT, 41, 2),
        wave(OPT + ".6.2", INT, 43, 2),
        wave(OPT + ".9.1", INT, -2100, 100),
        wave(OPT + ".9.2", INT, -2300, 100),
        wave(OPT + ".10.1", INT, -7400, 200),
        # constant and below -25 dBm so the demo alert is deterministic
        rec(OPT + ".10.2", INT, -26500),
    ],
    "ruijie": system("Ruijie Full Gigabit Layer 3 Switch (S5750C-28GT4XS-H) By Ruijie Networks, "
                     "RGOS 11.4(1)B12P20", ".1.3.6.1.4.1.4881.1.1.10.1.268",
                     "ruijie-dist-01", 432000)
    + interfaces("ruijie", ports("ruijie")) + lldp("ruijie")
    + [
        rec(".1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.4.1", STR, "Board"),
        wave(".1.3.6.1.4.1.4881.1.1.10.2.1.1.44.1.5.1", INT, 41, 2),
        rec(".1.3.6.1.4.1.4881.1.1.10.2.21.1.2.1.8.1", STR, "RGOS 11.4(1)B12P20"),
        rec(".1.3.6.1.4.1.4881.1.1.10.2.21.1.2.1.10.1", STR, "G1QH10P000123"),
        rec(".1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.2.1", STR, "Memory"),
        rec(".1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.6.1", G32, 524288),
        rec(".1.3.6.1.4.1.4881.1.1.10.2.35.1.1.1.7.1", G32, 199229),
        rec(".1.3.6.1.4.1.4881.1.1.10.2.36.1.2.1.2.1", STR, "CPU"),
        wave(".1.3.6.1.4.1.4881.1.1.10.2.36.1.2.1.5.1", INT, 15, 5),
    ],
    "fortigate": system("FortiGate-100F", ".1.3.6.1.4.1.12356.101.1.1041",
                        "fortigate-hq-01", 2_592_000)
    + interfaces("fortigate", ports("fortigate")) + lldp("fortigate")
    + entity("FG100F", "FG100FTK20000123")
    + [
        rec(".1.3.6.1.4.1.12356.101.4.1.1.0", STR, "v7.2.8,build1639,240313 (GA.M)"),
        wave(".1.3.6.1.4.1.12356.101.4.1.3.0", G32, 21, 8),
        wave(".1.3.6.1.4.1.12356.101.4.1.4.0", G32, 43, 3),
        wave(".1.3.6.1.4.1.12356.101.4.1.8.0", G32, 15234, 2000),
    ],
    "aruba": system("ArubaOS (MODEL: 515), Version 8.10.0.6", ".1.3.6.1.4.1.14823.1.2.111",
                    "aruba-ap-lobby", 259200)
    + interfaces("aruba", ports("aruba")) + lldp("aruba")
    + entity("AP-515", "CNKJK9P0AB")
    + [
        rec(".1.3.6.1.4.1.14823.2.2.1.1.1.11.1.2.1", INT, 1_000_000),
        rec(".1.3.6.1.4.1.14823.2.2.1.1.1.11.1.3.1", INT, 612_000),
        rec(".1.3.6.1.4.1.14823.2.2.1.2.1.10.0", STR, "52 C"),
        rec(".1.3.6.1.4.1.14823.2.2.1.2.1.13.1.2.1", STR, "CPU"),
        wave(".1.3.6.1.4.1.14823.2.2.1.2.1.13.1.3.1", INT, 12, 4),
    ],
}


def key(r):
    return tuple(int(p) for p in r[0].split("."))


def extra(name):
    path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "snmprec-extra", name + ".snmprec")
    with open(path) as f:
        return [tuple(line.rstrip("\n").split("|", 2)) for line in f if line.strip()]


def main(outdir):
    os.makedirs(outdir, exist_ok=True)
    for name, recs in VENDORS.items():
        recs = recs + extra(name)
        if len({r[0] for r in recs}) != len(recs):
            raise SystemExit(name + ": an OID is listed twice")
        with open(os.path.join(outdir, name + ".snmprec"), "w") as f:
            for oid, tag, val in sorted(recs, key=key):
                f.write(f"{oid}|{tag}|{val}\n")
    print("wrote", len(VENDORS), "files to", outdir)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "testdata/snmprec")
