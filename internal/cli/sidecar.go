package cli

import (
	"bytes"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/media"
)

// Sidecar modes of `clip create --sidecar`.
const (
	sidecarOn  = "on"
	sidecarOff = "off"
)

// sidecarContract is the form of the sidecar file. It grows only by new
// fields; a field that changes its meaning raises it.
const sidecarContract = 1

// clipSidecar is the JSON file beside a clip (`<clip>.json`): what the clip
// is, for a program that posts or files it, or an agent that picks one.
type clipSidecar struct {
	Contract int             `json:"contract"` // the form of this file
	Version  string          `json:"version"`  // the Trady that wrote it
	Clip     string          `json:"clip"`     // the clip's file name, in this folder
	Source   string          `json:"source"`   // the recording's name in Trady's list
	Moment   string          `json:"moment"`   // the moment's ID
	Title    string          `json:"title"`
	Category string          `json:"category"`
	Score    int             `json:"score"`
	Picked   bool            `json:"picked"` // picked with `trady moment add`, not scored
	StartSec float64         `json:"start_sec"`
	EndSec   float64         `json:"end_sec"`
	Frame    media.Frame     `json:"frame"`
	Width    int             `json:"width,omitempty"`  // 0 when the recording's size is unknown
	Height   int             `json:"height,omitempty"` // 0 when the recording's size is unknown
	Captions sidecarCaptions `json:"captions"`
	Heading  *sidecarHeading `json:"heading,omitempty"`  // the heading at the top of the clip; none without one
	Teaser   *sidecarSpan    `json:"teaser,omitempty"`   // the span played before the moment; none without one
	Loudness string          `json:"loudness,omitempty"` // the ffmpeg filter that brought the sound to one level; none without one
	Pauses   []sidecarSpan   `json:"pauses,omitempty"`   // the pauses cut out of the clip (--cut-pauses), in the recording's time
	Text     string          `json:"text"`               // the words spoken in the moment; "" without a transcript

	// Signals say what each signal added to the moment's score, when
	// `moment create --signals` named more than the words; none without
	Signals []inventory.MomentSignal `json:"signals,omitempty"`
}

type sidecarHeading struct {
	Text     string  `json:"text"`      // as given, before markup is dropped
	StartSec float64 `json:"start_sec"` // when it comes, in seconds from the clip's start: where the moment starts
	EndSec   float64 `json:"end_sec"`   // when it goes, in seconds from the clip's start
	Burned   bool    `json:"burned"`    // it is in the picture
}

// sidecarSpan is a span of the recording. The moment starts as many seconds
// into the clip as its teaser is long, less the pauses cut inside it.
type sidecarSpan struct {
	StartSec float64 `json:"start_sec"`
	EndSec   float64 `json:"end_sec"`
}

type sidecarCaptions struct {
	Mode  string `json:"mode"`  // burn, file or off, as asked
	Style string `json:"style"` // the caption style
	// StyleFile is the file name of the style file it came from, without
	// its folder; none for a built-in style
	StyleFile string `json:"style_file,omitempty"`
	Burned    bool   `json:"burned"`        // the captions are in the picture
	SRT       string `json:"srt,omitempty"` // the .srt's file name, in this folder
}

// tenthMS rounds sec to tenths of a millisecond, as pauses are cut.
func tenthMS(sec float64) float64 { return math.Round(sec*10_000) / 10_000 }

// sidecarPath is the path of the .json beside the clip at clipPath.
func sidecarPath(clipPath string) string {
	return strings.TrimSuffix(clipPath, filepath.Ext(clipPath)) + ".json"
}

// sidecarJSON is the sidecar of the clip at path, cut from moment m of src,
// with its heading, its teaser, the pauses cut out and its loudness when it
// has them.
func sidecarJSON(src inventory.Source, m inventory.Moment, path string, frame media.Frame, width, height int,
	mode string, style media.Style, styleFile string, burned bool, srt string, segs []inventory.Segment, heading *sidecarHeading, teaser *media.Span, pauses []media.Span, loudness bool) ([]byte, error) {
	sc := clipSidecar{
		Contract: sidecarContract, Version: Version, Clip: filepath.Base(path), Source: src.Name,
		Moment: m.ID, Title: m.Title, Category: m.Category, Score: m.Score, Picked: m.Picked, Signals: m.Signals,
		StartSec: m.StartSec, EndSec: m.EndSec, Frame: frame, Width: width, Height: height,
		Captions: sidecarCaptions{Mode: mode, Style: style.Name, Burned: burned},
		Heading:  heading,
		Text:     media.SpokenText(segs, m.StartSec, m.EndSec),
	}
	if teaser != nil {
		sc.Teaser = &sidecarSpan{StartSec: teaser.Start, EndSec: teaser.End}
	}
	for _, p := range pauses {
		sc.Pauses = append(sc.Pauses, sidecarSpan{StartSec: tenthMS(p.Start), EndSec: tenthMS(p.End)})
	}
	if loudness {
		sc.Loudness = media.Loudnorm
	}
	if srt != "" {
		sc.Captions.SRT = filepath.Base(srt)
	}
	if styleFile != "" {
		sc.Captions.StyleFile = filepath.Base(styleFile)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(sc); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
