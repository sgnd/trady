package media

import "testing"

// resetFilters forgets the cached CanBurnCaptions answer.
func resetFilters() {
	filtersMu.Lock()
	clear(filters)
	filtersMu.Unlock()
}

// freshFilters starts a test with no cached CanBurnCaptions answer and leaves
// none behind, so the result of a test does not depend on which test ran first.
func freshFilters(t *testing.T) {
	t.Helper()
	resetFilters()
	t.Cleanup(resetFilters)
}
