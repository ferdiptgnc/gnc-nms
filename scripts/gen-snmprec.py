#!/usr/bin/env python3
"""Generate snmpsim .snmprec files for the five demo/test vendors.

Each file is served by snmpsim with community = file basename.
Counters use snmpsim's `numeric` variation so traffic graphs move.
Run: python3 scripts/gen-snmprec.py testdata/snmprec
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

INT, STR, OID, C32, G32, TT, C64 = "2", "4", "6", "65", "66", "67", "70"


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


def interfaces(ports):
    """ports: list of (index, name, alias, speed_mbps, oper_up, in_rate, out_rate)."""
    out = []
    for idx, name, alias, mbps, up, rin, rout in ports:
        speed32 = min(mbps * 1_000_000, 4294967295)
        mac = "00" + format(0x1A2B3C00 + idx, "010x")
        oper = 1 if up else 2
        out += [
            rec(f"{IF}.1.{idx}", INT, idx),
            rec(f"{IF}.2.{idx}", STR, name),
            rec(f"{IF}.3.{idx}", INT, 6),
            rec(f"{IF}.4.{idx}", INT, 1500),
            rec(f"{IF}.5.{idx}", G32, speed32),
            rec(f"{IF}.6.{idx}", STR + "x", mac),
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


def ports(prefix, names):
    # 4 ports: uplink busy, access moderate, one idle, one down
    rates = [(4_000_000, 1_500_000), (600_000, 250_000), (20_000, 15_000), (0, 0)]
    out = []
    for i, n in enumerate(names):
        rin, rout = rates[i]
        out.append((i + 1, n, ["Uplink ke Core", "Pelanggan A", "Server", "Cadangan"][i],
                    10000 if i == 0 else 1000, i != 3, rin, rout))
    return out


VENDORS = {
    "cisco": system(
        "Cisco IOS Software [Amsterdam], Catalyst L3 Switch Software (CAT9K_IOSXE), "
        "Version 17.3.4, RELEASE SOFTWARE (fc3) IOS XE",
        ".1.3.6.1.4.1.9.1.2494", "cisco-core-01", 864000)
    + interfaces(ports("", ["Te1/1/1", "Gi1/0/1", "Gi1/0/2", "Gi1/0/3"]))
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
    + interfaces(ports("", ["sfp-sfpplus1", "ether1", "ether2", "ether3"]))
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
    + interfaces(ports("", ["TenGigabitEthernet 0/25", "GigabitEthernet 0/1",
                            "GigabitEthernet 0/2", "GigabitEthernet 0/3"]))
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
    + interfaces(ports("", ["wan1", "internal1", "dmz", "wan2"]))
    + entity("FG100F", "FG100FTK20000123")
    + [
        rec(".1.3.6.1.4.1.12356.101.4.1.1.0", STR, "v7.2.8,build1639,240313 (GA.M)"),
        wave(".1.3.6.1.4.1.12356.101.4.1.3.0", G32, 21, 8),
        wave(".1.3.6.1.4.1.12356.101.4.1.4.0", G32, 43, 3),
        wave(".1.3.6.1.4.1.12356.101.4.1.8.0", G32, 15234, 2000),
    ],
    "aruba": system("ArubaOS (MODEL: 515), Version 8.10.0.6", ".1.3.6.1.4.1.14823.1.2.111",
                    "aruba-ap-lobby", 259200)
    + interfaces(ports("", ["bond0", "eth0", "wifi0", "wifi1"]))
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


def main(outdir):
    os.makedirs(outdir, exist_ok=True)
    for name, recs in VENDORS.items():
        with open(os.path.join(outdir, name + ".snmprec"), "w") as f:
            for oid, tag, val in sorted(recs, key=key):
                f.write(f"{oid}|{tag}|{val}\n")
    print("wrote", len(VENDORS), "files to", outdir)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "testdata/snmprec")
