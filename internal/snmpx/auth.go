// Package snmpx wraps SNMP access for the poller.
package snmpx

// Auth holds SNMP credentials for v1, v2c or v3.
type Auth struct {
	Version   string `json:"version"` // "1", "2c" or "3"
	Community string `json:"community,omitempty"`
	User      string `json:"user,omitempty"`
	AuthProto string `json:"auth_proto,omitempty"` // MD5, SHA, SHA256, SHA512
	AuthPass  string `json:"auth_pass,omitempty"`
	PrivProto string `json:"priv_proto,omitempty"` // DES, AES, AES256
	PrivPass  string `json:"priv_pass,omitempty"`
}
