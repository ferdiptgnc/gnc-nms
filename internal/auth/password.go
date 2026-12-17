// Package auth handles passwords, sessions, API tokens and role checks.
package auth

import (
	"errors"

	"golang.org/x/crypto/bcrypt"
)

// Roles.
const (
	RolePlatformAdmin = "platform_admin"
	RoleNOC           = "noc"
	RoleTenantAdmin   = "tenant_admin"
	RoleTenantViewer  = "tenant_viewer"
)

// ValidRole reports whether r is a known role.
func ValidRole(r string) bool {
	switch r {
	case RolePlatformAdmin, RoleNOC, RoleTenantAdmin, RoleTenantViewer:
		return true
	}
	return false
}

// ErrWeakPassword is returned for passwords shorter than 8 characters.
var ErrWeakPassword = errors.New("password must be at least 8 characters")

// HashPassword returns a bcrypt hash (cost 12).
func HashPassword(pw string) (string, error) {
	if len(pw) < 8 {
		return "", ErrWeakPassword
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), 12)
	return string(h), err
}

// CheckPassword compares a password with its hash.
func CheckPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}
