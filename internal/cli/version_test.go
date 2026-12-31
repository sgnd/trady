package cli

import "testing"

// A program built by `go install ...@vX.Y.Z` has no version from the
// release build, and takes it from the module. Go gives a clean checkout at
// a release tag that tag too; for any other commit, or a changed checkout,
// it makes up a version, and the program stays dev.
func TestVersionOfAGoInstall(t *testing.T) {
	for _, c := range []struct{ set, module, want string }{
		{"v1.8.0", "v1.7.0", "v1.8.0"},
		{"dev", "v1.8.0", "v1.8.0"},
		{"dev", "v1.0.0-rc.1", "v1.0.0-rc.1"},
		{"dev", "", "dev"},
		{"dev", "(devel)", "dev"},
		{"dev", "v1.8.0+dirty", "dev"},
		{"dev", "v1.8.1-0.20261230174519-d1ec073aa5dd", "dev"},
	} {
		if got := versionOf(c.set, c.module); got != c.want {
			t.Errorf("versionOf(%q, %q) = %q, want %q", c.set, c.module, got, c.want)
		}
	}
}
