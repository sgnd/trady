package link

import (
	"errors"
	"strings"
	"testing"
)

// Each form of a link to one video is rebuilt as the one canonical link
// yt-dlp gets; the rest of the query and the fragment are dropped.
func TestParseAccepts(t *testing.T) {
	cases := map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":                   "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"http://youtube.com/watch?v=dQw4w9WgXcQ":                        "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ&t=42s&list=PL123":    "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com/watch?si=abc&v=dQw4w9WgXcQ#frag":       "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":                    "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ/":                   "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com/live/dQw4w9WgXcQ?feature=share":        "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ?si=xyz":                           "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"HTTPS://WWW.YOUTUBE.COM/watch?v=dQw4w9WgXcQ":                   "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.tiktok.com/@some.user_1/video/7301234567890123456": "https://www.tiktok.com/@some.user_1/video/7301234567890123456",
		"https://m.tiktok.com/@a/video/1?lang=en":                       "https://www.tiktok.com/@a/video/1",
		"http://tiktok.com/@a/video/1/":                                 "https://www.tiktok.com/@a/video/1",
	}
	for in, want := range cases {
		l, err := Parse(in)
		if err != nil || l.URL != want {
			t.Errorf("Parse(%q) = %q, %v; want %q", in, l.URL, err, want)
		}
	}
	l, _ := Parse("https://youtu.be/dQw4w9WgXcQ")
	if l.Site != "youtube" || l.ID != "dQw4w9WgXcQ" || l.Host() != "www.youtube.com" || l.DefaultName() != "youtube-dQw4w9WgXcQ" {
		t.Errorf("youtube link: %+v", l)
	}
	l, _ = Parse("https://www.tiktok.com/@a.b/video/123")
	if l.Site != "tiktok" || l.ID != "123" || l.User != "a.b" || l.Host() != "www.tiktok.com" || l.DefaultName() != "tiktok-123" {
		t.Errorf("tiktok link: %+v", l)
	}
}

// Every hostile or other link is refused with ErrInvalid.
func TestParseRefuses(t *testing.T) {
	cases := []string{
		"",
		"youtube.com/watch?v=dQw4w9WgXcQ",
		"file:///etc/passwd",
		"file://youtube.com/watch?v=dQw4w9WgXcQ",
		"javascript:alert(1)",
		"data:text/html,<script>",
		"ftp://youtube.com/watch?v=dQw4w9WgXcQ",
		"ytsearch:cats",
		"https://user:pass@www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://evil.com@www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com:443/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com:/watch?v=dQw4w9WgXcQ",
		"https://[::1]/watch?v=dQw4w9WgXcQ",
		"https://127.0.0.1/watch?v=dQw4w9WgXcQ",
		"https://169.254.169.254/latest/meta-data",
		"https://0x7f.1/watch?v=dQw4w9WgXcQ",
		"https://2130706433/watch?v=dQw4w9WgXcQ",
		"https://www.y\u043eutube.com/watch?v=dQw4w9WgXcQ", // Cyrillic о
		"https://xn--yutube-wqf.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com.evil.com/watch?v=dQw4w9WgXcQ",
		"https://evil.com/www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://evil.com/?u=https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com./watch?v=dQw4w9WgXcQ",
		"https://%77ww.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com/playlist?list=PL1234567890",
		"https://www.youtube.com/@channel",
		"https://www.youtube.com/watch?list=PL123",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&v=aaaaaaaaaaa",
		"https://www.youtube.com/watch?v=short",
		"https://www.youtube.com/watch?v=dQw4w9WgXc%51",
		"https://www.youtube.com/watch?v=-dQw4w9WgXcQ-",
		"https://youtu.be/",
		"https://vm.tiktok.com/ZMabc123/",
		"https://www.tiktok.com/t/ZTabc123/",
		"https://www.tiktok.com/@user",
		"https://www.tiktok.com/@user/video/12a",
		"https://www.tiktok.com/@us/er/video/1",
		"https://www.tiktok.com/@" + strings.Repeat("a", 65) + "/video/1",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ\n--exec=sh",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ --exec sh",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ\x1b[31m",
		"https://www.youtube.com\\@evil.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ" + strings.Repeat("&x=1", 600),
	}
	for _, in := range cases {
		if l, err := Parse(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("Parse(%q) = %+v, %v; want it refused", in, l, err)
		}
	}
	if _, err := Parse("https://evil.com/x"); err == nil || !strings.Contains(err.Error(), "youtube.com, youtu.be and tiktok.com") {
		t.Errorf("the refusal of another host does not say which hosts: %v", err)
	}
}

// LooksLikeLink tells a link from a file path, also a Windows path with a
// drive letter.
func TestLooksLikeLink(t *testing.T) {
	for w, want := range map[string]bool{
		"https://youtu.be/dQw4w9WgXcQ": true, "javascript:alert(1)": true, "file:///etc/passwd": true,
		`C:\talks\ep1.mp4`: false, "C:/talks/ep1.mp4": false, "./ep1.mp4": false, "ep1": false, "/tmp/a:b.mp4": false,
	} {
		if got := LooksLikeLink(w); got != want {
			t.Errorf("LooksLikeLink(%q) = %v, want %v", w, got, want)
		}
	}
}

// Whatever the input, Parse does not panic, and what it takes is a
// canonical link on one of the two hosts, in plain ASCII.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"https://youtu.be/dQw4w9WgXcQ", "https://www.tiktok.com/@a/video/1", "https://a@b:1/", "javascript:x", "https://[::1]/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		l, err := Parse(s)
		if err != nil {
			return
		}
		ok := strings.HasPrefix(l.URL, "https://www.youtube.com/watch?v=") || strings.HasPrefix(l.URL, "https://www.tiktok.com/@")
		if !ok || len(l.URL) > MaxLen || strings.ContainsFunc(l.URL, func(r rune) bool { return r <= ' ' || r >= 0x7f }) {
			t.Fatalf("Parse(%q) took %q", s, l.URL)
		}
		if again, err := Parse(l.URL); err != nil || again != l {
			t.Fatalf("the canonical link %q does not parse to itself: %+v %v", l.URL, again, err)
		}
	})
}
