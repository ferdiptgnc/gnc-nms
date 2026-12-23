// Package store holds tenant-scoped repositories over PostgreSQL.
//
// Every method that reads or writes tenant-owned data takes a Scope. A row
// outside the scope behaves exactly like a missing row (ErrNotFound), so
// callers never learn that another tenant's object exists.
package store

import (
	"errors"
	"fmt"
	"slices"
)

// ErrNotFound is returned for missing rows and rows outside the caller's scope.
var ErrNotFound = errors.New("not found")

// ErrInvalid is returned for input that violates a store rule.
var ErrInvalid = errors.New("invalid input")

// ErrParentCycle is returned when a parent device would close a loop.
var ErrParentCycle = fmt.Errorf("%w: parent cycle", ErrInvalid)

// ErrConflict is returned when a unique rule is violated (e.g. duplicate device IP in a tenant).
var ErrConflict = errors.New("conflict")

// Scope lists the tenants a caller may access.
type Scope struct {
	All       bool
	TenantIDs []int64
}

// Allows reports whether the scope covers tenantID.
func (s Scope) Allows(tenantID int64) bool {
	return s.All || slices.Contains(s.TenantIDs, tenantID)
}

// args returns the two SQL parameters used by the scope predicate
// "($n::bool OR tenant_id = ANY($n+1))".
func (s Scope) args() (bool, []int64) {
	ids := s.TenantIDs
	if ids == nil {
		ids = []int64{}
	}
	return s.All, ids
}
