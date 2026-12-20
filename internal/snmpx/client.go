package snmpx

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gosnmp/gosnmp"
)

type kind uint8

const (
	kMissing kind = iota
	kInt
	kUint
	kBytes
	kOID
)

// Value is one SNMP variable value.
type Value struct {
	k kind
	i int64
	u uint64
	b []byte
	s string
}

// Int builds an INTEGER value.
func Int(n int64) Value { return Value{k: kInt, i: n} }

// Uint builds a Counter/Gauge/TimeTicks value.
func Uint(n uint64) Value { return Value{k: kUint, u: n} }

// Str builds an OCTET STRING value.
func Str(s string) Value { return Value{k: kBytes, b: []byte(s)} }

// Bytes builds an OCTET STRING value from raw bytes.
func Bytes(b []byte) Value { return Value{k: kBytes, b: b} }

// OID builds an OBJECT IDENTIFIER value.
func OID(s string) Value { return Value{k: kOID, s: Normalize(s)} }

// Exists reports whether the agent returned a value (not noSuchObject/Instance).
func (v Value) Exists() bool { return v.k != kMissing }

// Int returns the value as int64 when numeric.
func (v Value) Int() (int64, bool) {
	switch v.k {
	case kInt:
		return v.i, true
	case kUint:
		return int64(v.u), true
	case kBytes: // some agents return numbers as strings
		n, err := strconv.ParseInt(strings.TrimSpace(string(v.b)), 10, 64)
		return n, err == nil
	}
	return 0, false
}

// Uint returns the value as uint64 when numeric and non-negative.
func (v Value) Uint() (uint64, bool) {
	switch v.k {
	case kUint:
		return v.u, true
	case kInt:
		return uint64(v.i), v.i >= 0
	case kBytes:
		n, err := strconv.ParseUint(strings.TrimSpace(string(v.b)), 10, 64)
		return n, err == nil
	}
	return 0, false
}

// Float returns any numeric value as float64; strings are parsed from their
// leading number ("47 C" → 47).
func (v Value) Float() (float64, bool) {
	switch v.k {
	case kInt:
		return float64(v.i), true
	case kUint:
		return float64(v.u), true
	case kBytes:
		s := strings.TrimSpace(string(v.b))
		end := 0
		for end < len(s) && (s[end] == '-' || s[end] == '.' || (s[end] >= '0' && s[end] <= '9')) {
			end++
		}
		f, err := strconv.ParseFloat(s[:end], 64)
		return f, err == nil
	}
	return 0, false
}

// String returns a printable, valid UTF-8 rendering of the value.
func (v Value) String() string {
	switch v.k {
	case kInt:
		return strconv.FormatInt(v.i, 10)
	case kUint:
		return strconv.FormatUint(v.u, 10)
	case kBytes:
		return Sanitize(v.b)
	case kOID:
		return v.s
	}
	return ""
}

// Raw returns the raw octets of an OCTET STRING.
func (v Value) Raw() []byte { return v.b }

// Type names the value's wire kind: "int", "uint", "octets", "oid", or ""
// when the agent returned no value.
func (v Value) Type() string {
	switch v.k {
	case kInt:
		return "int"
	case kUint:
		return "uint"
	case kBytes:
		return "octets"
	case kOID:
		return "oid"
	}
	return ""
}

// PDU is one variable binding.
type PDU struct {
	OID   string
	Value Value
}

// Client is the subset of SNMP the poller uses.
type Client interface {
	Get(ctx context.Context, oids ...string) (map[string]Value, error)
	Walk(ctx context.Context, root string) ([]PDU, error)
	// WalkLimit walks root but stops after max values (max <= 0: no limit);
	// truncated reports that the subtree held more.
	WalkLimit(ctx context.Context, root string, max int) (pdus []PDU, truncated bool, err error)
	Close() error
}

// Sanitize converts SNMP octets to valid UTF-8 text: invalid bytes become
// U+FFFD and trailing NULs/whitespace are removed. Markup is kept verbatim;
// escaping is the renderer's job.
func Sanitize(b []byte) string {
	s := string(b)
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	return strings.TrimRight(s, "\x00 \t\r\n")
}

// Normalize returns an OID with exactly one leading dot.
func Normalize(oid string) string { return "." + strings.Trim(oid, ".") }

// Index returns the instance suffix of oid under root ("" if not under it).
func Index(oid, root string) string {
	oid, root = Normalize(oid), Normalize(root)
	if !strings.HasPrefix(oid, root+".") {
		return ""
	}
	return oid[len(root)+1:]
}

// HasPrefix reports whether oid equals prefix or lies under it, comparing
// whole sub-identifiers (".1.3.6.1.4.1.149880" is not under ".1.3.6.1.4.1.14988").
func HasPrefix(oid, prefix string) bool {
	oid, prefix = Normalize(oid), Normalize(prefix)
	return oid == prefix || strings.HasPrefix(oid, prefix+".")
}

// CompareOID orders OIDs numerically by sub-identifier.
func CompareOID(a, b string) int {
	as, bs := strings.Split(strings.Trim(a, "."), "."), strings.Split(strings.Trim(b, "."), ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		x, _ := strconv.ParseUint(as[i], 10, 64)
		y, _ := strconv.ParseUint(bs[i], 10, 64)
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return len(as) - len(bs)
}

// --- real client over gosnmp ---

type gsClient struct{ g *gosnmp.GoSNMP }

// Dial connects to host ("ip" or "ip:port"; default port 161).
func Dial(host string, a Auth, timeout time.Duration) (Client, error) {
	g := &gosnmp.GoSNMP{
		Target:             host,
		Port:               161,
		Timeout:            timeout,
		Retries:            1,
		MaxRepetitions:     20,
		ExponentialTimeout: false,
	}
	if h, p, ok := strings.Cut(host, ":"); ok && !strings.Contains(p, ":") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil, fmt.Errorf("bad port in %q", host)
		}
		g.Target, g.Port = h, uint16(n)
	}
	switch a.Version {
	case "1":
		g.Version, g.Community = gosnmp.Version1, a.Community
	case "2c", "":
		g.Version, g.Community = gosnmp.Version2c, a.Community
	case "3":
		g.Version = gosnmp.Version3
		g.SecurityModel = gosnmp.UserSecurityModel
		usm := &gosnmp.UsmSecurityParameters{UserName: a.User}
		g.MsgFlags = gosnmp.NoAuthNoPriv
		if a.AuthProto != "" {
			usm.AuthenticationProtocol = authProto(a.AuthProto)
			usm.AuthenticationPassphrase = a.AuthPass
			g.MsgFlags = gosnmp.AuthNoPriv
		}
		if a.PrivProto != "" {
			usm.PrivacyProtocol = privProto(a.PrivProto)
			usm.PrivacyPassphrase = a.PrivPass
			g.MsgFlags = gosnmp.AuthPriv
		}
		g.SecurityParameters = usm
	default:
		return nil, fmt.Errorf("unknown SNMP version %q", a.Version)
	}
	if err := g.Connect(); err != nil {
		return nil, err
	}
	return &gsClient{g: g}, nil
}

func authProto(s string) gosnmp.SnmpV3AuthProtocol {
	switch strings.ToUpper(s) {
	case "MD5":
		return gosnmp.MD5
	case "SHA224":
		return gosnmp.SHA224
	case "SHA256":
		return gosnmp.SHA256
	case "SHA384":
		return gosnmp.SHA384
	case "SHA512":
		return gosnmp.SHA512
	}
	return gosnmp.SHA
}

func privProto(s string) gosnmp.SnmpV3PrivProtocol {
	switch strings.ToUpper(s) {
	case "DES":
		return gosnmp.DES
	case "AES192":
		return gosnmp.AES192
	case "AES256":
		return gosnmp.AES256
	case "AES192C":
		return gosnmp.AES192C
	case "AES256C":
		return gosnmp.AES256C
	}
	return gosnmp.AES
}

func convert(p gosnmp.SnmpPDU) Value {
	switch p.Type {
	case gosnmp.NoSuchObject, gosnmp.NoSuchInstance, gosnmp.EndOfMibView, gosnmp.Null:
		return Value{}
	case gosnmp.OctetString, gosnmp.Opaque, gosnmp.IPAddress:
		switch v := p.Value.(type) {
		case []byte:
			return Bytes(v)
		case string:
			return Str(v)
		}
		return Str(fmt.Sprint(p.Value))
	case gosnmp.ObjectIdentifier:
		s, _ := p.Value.(string)
		return OID(s)
	case gosnmp.Integer:
		return Int(gosnmp.ToBigInt(p.Value).Int64())
	default: // Counter32, Gauge32, TimeTicks, Counter64, Uinteger32
		n := gosnmp.ToBigInt(p.Value)
		if n.Sign() < 0 || n.Cmp(new(big.Int).SetUint64(^uint64(0))) > 0 {
			return Int(n.Int64())
		}
		return Uint(n.Uint64())
	}
}

func (c *gsClient) Get(ctx context.Context, oids ...string) (map[string]Value, error) {
	out := make(map[string]Value, len(oids))
	c.g.Context = ctx
	for start := 0; start < len(oids); start += 30 { // keep PDUs small
		end := min(start+30, len(oids))
		req := make([]string, 0, end-start)
		for _, o := range oids[start:end] {
			req = append(req, Normalize(o))
		}
		pkt, err := c.g.Get(req)
		if err != nil {
			return nil, err
		}
		for _, v := range pkt.Variables {
			out[Normalize(v.Name)] = convert(v)
		}
	}
	for _, o := range oids {
		if _, ok := out[Normalize(o)]; !ok {
			out[Normalize(o)] = Value{}
		}
	}
	return out, nil
}

func (c *gsClient) Walk(ctx context.Context, root string) ([]PDU, error) {
	c.g.Context = ctx
	var pdus []gosnmp.SnmpPDU
	var err error
	if c.g.Version == gosnmp.Version1 {
		pdus, err = c.g.WalkAll(Normalize(root))
	} else {
		pdus, err = c.g.BulkWalkAll(Normalize(root))
	}
	if err != nil {
		return nil, err
	}
	out := make([]PDU, 0, len(pdus))
	for _, p := range pdus {
		v := convert(p)
		if v.Exists() {
			out = append(out, PDU{OID: Normalize(p.Name), Value: v})
		}
	}
	return out, nil
}

// errWalkFull stops a gosnmp walk once WalkLimit has collected enough.
var errWalkFull = errors.New("snmpx: walk limit reached")

func (c *gsClient) WalkLimit(ctx context.Context, root string, max int) ([]PDU, bool, error) {
	c.g.Context = ctx
	var out []PDU
	truncated := false
	fn := func(p gosnmp.SnmpPDU) error {
		v := convert(p)
		if !v.Exists() {
			return nil
		}
		if max > 0 && len(out) >= max {
			truncated = true
			return errWalkFull
		}
		out = append(out, PDU{OID: Normalize(p.Name), Value: v})
		return nil
	}
	var err error
	if c.g.Version == gosnmp.Version1 {
		err = c.g.Walk(Normalize(root), fn)
	} else {
		err = c.g.BulkWalk(Normalize(root), fn)
	}
	if err != nil && !errors.Is(err, errWalkFull) {
		return nil, false, err
	}
	return out, truncated, nil
}

func (c *gsClient) Close() error {
	if c.g.Conn != nil {
		return c.g.Conn.Close()
	}
	return nil
}

// --- in-memory fake for tests ---

// Fake is a map-backed Client.
type Fake struct{ data map[string]Value }

// NewFake builds a Fake from OID → Value.
func NewFake(m map[string]Value) *Fake {
	d := make(map[string]Value, len(m))
	for k, v := range m {
		d[Normalize(k)] = v
	}
	return &Fake{data: d}
}

// Get implements Client.
func (f *Fake) Get(_ context.Context, oids ...string) (map[string]Value, error) {
	out := make(map[string]Value, len(oids))
	for _, o := range oids {
		out[Normalize(o)] = f.data[Normalize(o)]
	}
	return out, nil
}

// Walk implements Client.
func (f *Fake) Walk(_ context.Context, root string) ([]PDU, error) {
	var out []PDU
	for k, v := range f.data {
		if Index(k, root) != "" {
			out = append(out, PDU{OID: k, Value: v})
		}
	}
	sort.Slice(out, func(i, j int) bool { return CompareOID(out[i].OID, out[j].OID) < 0 })
	return out, nil
}

// WalkLimit implements Client.
func (f *Fake) WalkLimit(ctx context.Context, root string, max int) ([]PDU, bool, error) {
	out, err := f.Walk(ctx, root)
	if err != nil {
		return nil, false, err
	}
	if max > 0 && len(out) > max {
		return out[:max], true, nil
	}
	return out, false, nil
}

// Close implements Client.
func (f *Fake) Close() error { return nil }
