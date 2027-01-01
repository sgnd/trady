//go:build windows

package cli

// mayWrite answers nil on Windows: only a write tells what the access
// lists of a folder allow, and a dry run writes nothing. tryFolder does
// that write before a run starts.
func mayWrite(string) error { return nil }
