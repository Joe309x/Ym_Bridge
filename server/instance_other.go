//go:build !windows

package main

// Non-Windows builds are development/test front-ends; the
// single-instance tray behaviour is a Windows GUI concern, so every
// launch is primary here and the port check in main still applies.

func registerShowWindow(func()) {}

func acquireSingleInstance() (primary bool, release func()) {
	return true, func() {}
}
