package link

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// The whole argument list is pinned: any change to what Trady passes
// yt-dlp is a change to this test and to docs/features/links.md.
func TestArgsPinned(t *testing.T) {
	yt, _ := Parse("https://youtu.be/dQw4w9WgXcQ")
	tt, _ := Parse("https://www.tiktok.com/@a.b/video/123")
	base := []string{
		"--ignore-config", "--no-plugin-dirs", "--no-cookies", "--no-cookies-from-browser", "--no-exec", "--no-playlist",
		"--match-filters", "!is_live & duration <= 14400",
		"--max-filesize", "4G",
		"--socket-timeout", "30",
		"-f", "bv*[height<=?1080]+ba/b[height<=?1080]/wv*+ba/w",
		"--no-progress",
		"-o", "source.%(ext)s",
	}
	info := []string{"--write-info-json", "--no-write-comments", "--write-subs", "--sub-langs", "all,-live_chat"}
	cases := []struct {
		l        Link
		keepInfo bool
		want     []string
	}{
		{yt, false, append(slices.Clone(base), "--", "https://www.youtube.com/watch?v=dQw4w9WgXcQ")},
		{tt, false, append(slices.Clone(base), "--", "https://www.tiktok.com/@a.b/video/123")},
		{yt, true, append(append(slices.Clone(base), info...), "--", "https://www.youtube.com/watch?v=dQw4w9WgXcQ")},
		{tt, true, append(append(slices.Clone(base), info...), "--", "https://www.tiktok.com/@a.b/video/123")},
	}
	for _, c := range cases {
		if got := Args(c.l, c.keepInfo); !slices.Equal(got, c.want) {
			t.Errorf("Args(%s, %v) =\n%q\nwant\n%q", c.l.URL, c.keepInfo, got, c.want)
		}
	}
	// no option that would let a site or a config in: these never appear
	for _, a := range Args(yt, true) {
		for _, bad := range []string{"--impersonate", "--cookies", "--exec", "--use-postprocessor", "--config-location", "--batch-file", "--load-info-json", "-U", "--update"} {
			if a == bad || strings.HasPrefix(a, bad+"=") {
				t.Errorf("Args passes %s", a)
			}
		}
	}
}

// yt-dlp gets the listed variables only, plus NO_COLOR and
// YTDLP_NO_PLUGINS; proxies in either case; on Windows the names match in
// any case.
func TestEnv(t *testing.T) {
	environ := []string{
		"PATH=/bin", "HOME=/h", "TMPDIR=/t", "LANG=C", "LC_ALL=C", "XDG_CACHE_HOME=/c",
		"https_proxy=http://p:1", "HTTPS_PROXY=http://p:1", "NO_PROXY=x",
		"PYTHONPATH=/evil", "PYTHONHOME=/evil", "SSLKEYLOGFILE=/k", "SSL_CERT_FILE=/ca", "REQUESTS_CA_BUNDLE=/ca", "CURL_CA_BUNDLE=/ca",
		"AWS_SECRET_ACCESS_KEY=s", "TRADY_VAULT_PASS=p", "TRADY_HOME=/x", "YTDLP_NO_PLUGINS=", "NO_COLOR=",
		"SystemRoot=C:\\Windows", "path=/lower",
	}
	got := Env(environ, "linux")
	want := []string{"PATH=/bin", "HOME=/h", "TMPDIR=/t", "LANG=C", "LC_ALL=C", "XDG_CACHE_HOME=/c",
		"https_proxy=http://p:1", "HTTPS_PROXY=http://p:1", "NO_PROXY=x", "NO_COLOR=1", "YTDLP_NO_PLUGINS=1"}
	if !slices.Equal(got, want) {
		t.Errorf("linux env =\n%q\nwant\n%q", got, want)
	}
	win := Env(environ, "windows")
	for _, kv := range []string{"SystemRoot=C:\\Windows", "path=/lower", "PATH=/bin"} {
		if !slices.Contains(win, kv) {
			t.Errorf("windows env lacks %s: %q", kv, win)
		}
	}
	for _, kv := range win {
		if strings.HasPrefix(kv, "PYTHON") || strings.HasPrefix(kv, "TRADY_") || strings.HasPrefix(kv, "SSL") || strings.HasPrefix(kv, "AWS") {
			t.Errorf("windows env passes %s", kv)
		}
	}
}

// The version must be at least the floor, as a release or a nightly;
// anything else is refused with the text it saw, cleaned.
func TestParseVersion(t *testing.T) {
	for _, ok := range []string{"2026.10.26", "2026.12.12\n", "2026.10.26.123456", "2027.01.02"} {
		if _, err := ParseVersion(ok); err != nil {
			t.Errorf("ParseVersion(%q): %v", ok, err)
		}
	}
	for in, want := range map[string]error{
		"2026.10.25": ErrTooOld, "2024.01.01": ErrTooOld, "2026.10.25.235959": ErrTooOld,
		"": ErrVersion, "yt-dlp 2026.12.12": ErrVersion, "2026.1.1": ErrVersion, "\x1b[31m2026.12.12": ErrVersion,
	} {
		_, err := ParseVersion(in)
		if !errors.Is(err, want) {
			t.Errorf("ParseVersion(%q) = %v, want %v", in, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "\x1b") {
			t.Errorf("ParseVersion(%q) shows an escape: %q", in, err)
		}
	}
}

// The command line a person can paste is the same call, in a POSIX shell.
func TestCommandLine(t *testing.T) {
	yt, _ := Parse("https://youtu.be/dQw4w9WgXcQ")
	got := CommandLine("/home/me/my trady/sources/ab12", "/usr/local/bin/yt-dlp", Args(yt, false))
	want := "cd '/home/me/my trady/sources/ab12' && /usr/local/bin/yt-dlp --ignore-config --no-plugin-dirs --no-cookies --no-cookies-from-browser --no-exec --no-playlist" +
		" --match-filters '!is_live & duration <= 14400' --max-filesize 4G --socket-timeout 30 -f 'bv*[height<=?1080]+ba/b[height<=?1080]/wv*+ba/w'" +
		" --no-progress -o 'source.%(ext)s' -- 'https://www.youtube.com/watch?v=dQw4w9WgXcQ'"
	if got != want {
		t.Errorf("CommandLine =\n%s\nwant\n%s", got, want)
	}
	if q := Quote("it's $HOME"); q != `'it'\''s $HOME'` {
		t.Errorf("Quote: %s", q)
	}
}
