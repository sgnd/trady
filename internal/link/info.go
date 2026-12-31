package link

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Info is the part of yt-dlp's info file that Trady keeps. The file yt-dlp
// writes also holds the list of formats with signed addresses on the
// site's servers, the request headers and the cookies the site set in
// that session; RewriteInfo drops all of it.
type Info struct {
	ID         string    `json:"id,omitempty"`
	Title      string    `json:"title,omitempty"`
	Uploader   string    `json:"uploader,omitempty"`
	UploadDate string    `json:"upload_date,omitempty"`
	Duration   float64   `json:"duration,omitempty"`
	Chapters   []Chapter `json:"chapters,omitempty"`
	Language   string    `json:"language,omitempty"`
	WebpageURL string    `json:"webpage_url,omitempty"`
	Heatmap    []Heat    `json:"heatmap,omitempty"`
}

// Heat is how often viewers replay one part of the video, 0 to 1, against
// its most replayed part.
type Heat struct {
	StartTime float64 `json:"start_time"`
	EndTime   float64 `json:"end_time"`
	Value     float64 `json:"value"`
}

// Chapter is one chapter of the video, as yt-dlp gives it.
type Chapter struct {
	StartTime float64 `json:"start_time"`
	EndTime   float64 `json:"end_time"`
	Title     string  `json:"title"`
}

// maxInfo is the largest info file Trady reads.
const maxInfo = 64 << 20

// ReadInfo reads the fields of Info from an info file, at most maxInfo of it.
func ReadInfo(r io.Reader) (Info, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxInfo+1))
	if err != nil {
		return Info{}, err
	}
	if len(b) > maxInfo {
		return Info{}, errors.New("the info file is larger than 64 MiB")
	}
	var info Info
	return info, json.Unmarshal(b, &info)
}

// RewriteInfo reads the info file at path with a typed parser and writes
// it again with only the fields of Info, owner-only (0600). A file it
// cannot read is an error, and the caller removes it.
func RewriteInfo(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	info, err := ReadInfo(f)
	f.Close()
	if err != nil {
		return err
	}
	out, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".info-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(out, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
