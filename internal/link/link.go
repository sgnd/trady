// Package link fetches the one video of a YouTube or TikTok link with the
// yt-dlp the person installed, run as a separate program. Trady itself
// opens no connection: this package checks the link, builds the argument
// list, runs yt-dlp with a fixed set of options and limits, and checks
// what it wrote. It imports no network package (TestNoNetworkCode).
package link

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

// MaxLen is the longest link Trady reads, in bytes.
const MaxLen = 2048

// Link is a link Trady checked, rebuilt from its parts. yt-dlp gets URL,
// never the text the person typed.
type Link struct {
	Site string `json:"site"`           // youtube or tiktok
	ID   string `json:"id"`             // the video's ID
	User string `json:"user,omitempty"` // the TikTok account in the link
	URL  string `json:"url"`            // the canonical https link
}

// Host is the host of the canonical link: the one place the link goes.
func (l Link) Host() string {
	if l.Site == "tiktok" {
		return "www.tiktok.com"
	}
	return "www.youtube.com"
}

// DefaultName is the recording's name when the person gives none.
func (l Link) DefaultName() string { return l.Site + "-" + l.ID }

// InvalidError says why a link is refused.
type InvalidError struct{ Reason string }

func (e *InvalidError) Error() string { return "the link is refused: " + e.Reason }

// ErrInvalid matches every InvalidError with errors.Is.
var ErrInvalid = errors.New("the link is refused")

func (e *InvalidError) Is(target error) bool { return target == ErrInvalid }

func refuse(format string, a ...any) error { return &InvalidError{Reason: fmt.Sprintf(format, a...)} }

// hosts are the only hosts Trady takes, matched exactly in lower case.
var hosts = map[string]string{
	"youtube.com": "youtube", "www.youtube.com": "youtube", "m.youtube.com": "youtube", "youtu.be": "youtu.be",
	"tiktok.com": "tiktok", "www.tiktok.com": "tiktok", "m.tiktok.com": "tiktok",
}

var (
	youtubeID  = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	tiktokUser = regexp.MustCompile(`^[A-Za-z0-9._]{1,64}$`)
	tiktokID   = regexp.MustCompile(`^[0-9]{1,24}$`)
	scheme     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]+:`)
)

// LooksLikeLink says whether a word on the command line is meant as a
// link: it starts with a scheme of two letters or more (a Windows drive
// such as C: has one).
func LooksLikeLink(w string) bool { return scheme.MatchString(w) }

// Parse checks raw and rebuilds it as a canonical https link. It takes
// http and https links to one video on the hosts above, with no user
// name, password or port in them, in plain ASCII and at most MaxLen bytes.
// Other parts of the query and the fragment are dropped.
func Parse(raw string) (Link, error) {
	if len(raw) > MaxLen {
		return Link{}, refuse("it is longer than %d bytes", MaxLen)
	}
	for _, r := range raw {
		if r <= ' ' || r >= 0x7f || r == '\\' {
			return Link{}, refuse("it holds a space, a control character, a \\ or a character outside plain ASCII")
		}
	}
	sch, rest, ok := strings.Cut(raw, "://")
	if !ok {
		if s, _, has := strings.Cut(raw, ":"); has {
			return Link{}, refuse("only http and https links are taken, not %s:", strings.ToLower(s))
		}
		return Link{}, refuse("it is not a link")
	}
	if s := strings.ToLower(sch); s != "http" && s != "https" {
		return Link{}, refuse("only http and https links are taken, not %s:", s)
	}
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		end = len(rest)
	}
	authority, tail := rest[:end], rest[end:]
	switch {
	case strings.Contains(authority, "@"):
		return Link{}, refuse("it holds a user name or a password")
	case strings.HasPrefix(authority, "["):
		return Link{}, refuse("its host is an IP address")
	case strings.Contains(authority, ":"):
		return Link{}, refuse("it names a port")
	}
	host := strings.ToLower(authority)
	if _, err := netip.ParseAddr(host); err == nil {
		return Link{}, refuse("its host is an IP address")
	}
	site, ok := hosts[host]
	if !ok {
		return Link{}, refuse("Trady takes links to youtube.com, youtu.be and tiktok.com only, not %s", host)
	}
	tail, _, _ = strings.Cut(tail, "#")
	path, query, _ := strings.Cut(tail, "?")
	path = strings.TrimSuffix(path, "/")
	switch site {
	case "youtu.be":
		return youtube(strings.TrimPrefix(path, "/"))
	case "youtube":
		if path == "/watch" {
			return youtube(queryValue(query, "v"))
		}
		for _, p := range []string{"/shorts/", "/live/"} {
			if id, ok := strings.CutPrefix(path, p); ok {
				return youtube(id)
			}
		}
		return Link{}, refuse("it is not a link to one YouTube video (watch?v=, shorts/, live/ or youtu.be/)")
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "@") || parts[1] != "video" {
		return Link{}, refuse("it is not a link to one TikTok video (tiktok.com/@user/video/ID)")
	}
	user := strings.TrimPrefix(parts[0], "@")
	if !tiktokUser.MatchString(user) || !tiktokID.MatchString(parts[2]) {
		return Link{}, refuse("the TikTok account or video ID is not in the form TikTok gives")
	}
	return Link{Site: "tiktok", ID: parts[2], User: user,
		URL: "https://www.tiktok.com/@" + user + "/video/" + parts[2]}, nil
}

func youtube(id string) (Link, error) {
	if !youtubeID.MatchString(id) {
		return Link{}, refuse("the YouTube video ID is not 11 letters, digits, - or _")
	}
	return Link{Site: "youtube", ID: id, URL: "https://www.youtube.com/watch?v=" + id}, nil
}

// queryValue is the value of key in a query, as written; "" when the
// key is not there or is there more than once.
func queryValue(query, key string) string {
	var v string
	n := 0
	for _, kv := range strings.Split(query, "&") {
		if k, val, _ := strings.Cut(kv, "="); k == key {
			v = val
			n++
		}
	}
	if n != 1 {
		return ""
	}
	return v
}
