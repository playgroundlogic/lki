// Package adapter is a minimal framework adapter built outside the lki
// module. It exists to prove that Surface A (package gauntlet) is usable
// from another module through exported identifiers only: if an internal
// type leaks into the contract, this module stops building.
package adapter
