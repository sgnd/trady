//go:build !windows

package sealdb

// inUse is false: these systems rename over a file that is open.
var inUse = func(error) bool { return false }
