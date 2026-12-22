//go:build !race

package routeros

// RaceEnabled reports a -race build to the tests of both test packages.
const RaceEnabled = false
