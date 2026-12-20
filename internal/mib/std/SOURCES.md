# Bundled MIB modules

Standard IETF (and IANA-maintained) MIB modules, parsed by `internal/mib` to
resolve OID names. Files are the module texts as published; this copy was taken
from the `mibs/` directory of the LibreNMS repository, which carries the RFC
texts. Vendor MIBs are not bundled (redistribution rights unclear): GNC uploads
them from the MIB page. LLDP-MIB is an IEEE 802.1AB module, not IETF, and is
not bundled for the same reason.

| File | Module | Source | Revision |
|---|---|---|---|
| SNMPv2-SMI.txt | SNMPv2-SMI | RFC 2578 | |
| SNMPv2-TC.txt | SNMPv2-TC | RFC 2579 | |
| SNMPv2-CONF.txt | SNMPv2-CONF | RFC 2580 | |
| SNMPv2-MIB.txt | SNMPv2-MIB | RFC 3418 | 2002-10-16 |
| IANAifType-MIB.txt | IANAifType-MIB | IANA registry (originally RFC 1573, RFC 2863) | 2026-10-23 |
| IF-MIB.txt | IF-MIB | RFC 2863 | 2000-06-14 |
| SNMP-FRAMEWORK-MIB.txt | SNMP-FRAMEWORK-MIB | RFC 3411 | 2002-10-14 |
| UUID-TC-MIB.txt | UUID-TC-MIB | RFC 6933 | 2013-04-05 |
| IANA-ENTITY-MIB.txt | IANA-ENTITY-MIB | IANA registry (defined by RFC 6933) | 2015-07-16 |
| ENTITY-MIB.txt | ENTITY-MIB | RFC 6933 | 2013-04-05 |
| ENTITY-SENSOR-MIB.txt | ENTITY-SENSOR-MIB | RFC 3433 | 2002-12-16 |
| HOST-RESOURCES-MIB.txt | HOST-RESOURCES-MIB | RFC 2790 | 2000-03-06 |
| HOST-RESOURCES-TYPES.txt | HOST-RESOURCES-TYPES | RFC 2790 | 2000-03-06 |
| POWER-ETHERNET-MIB.txt | POWER-ETHERNET-MIB | RFC 3621 | 2003-11-24 |
| BRIDGE-MIB.txt | BRIDGE-MIB | RFC 4188 | 2005-09-19 |
| P-BRIDGE-MIB.txt | P-BRIDGE-MIB | RFC 4363 | 2006-01-09 |
| Q-BRIDGE-MIB.txt | Q-BRIDGE-MIB | RFC 4363 | 2006-01-09 |
| RMON-MIB.txt | RMON-MIB | RFC 2819 | 2000-05-11 |
| RMON2-MIB.txt | RMON2-MIB | RFC 4502 | 2006-05-02 |
| TOKEN-RING-RMON-MIB.txt | TOKEN-RING-RMON-MIB | RFC 1513 | |
| RFC1155-SMI.txt | RFC1155-SMI | RFC 1155 | |
| RFC-1212.txt | RFC-1212 | RFC 1212 | |
| RFC-1215.txt | RFC-1215 | RFC 1215 | |
| RFC1213-MIB.txt | RFC1213-MIB | RFC 1213 | |
| RFC1271-MIB.txt | RFC1271-MIB | RFC 1271 | |

RMON-MIB, RMON2-MIB, TOKEN-RING-RMON-MIB and the SMIv1 modules are here only
because Q-BRIDGE-MIB imports `TimeFilter` through RMON2-MIB.
