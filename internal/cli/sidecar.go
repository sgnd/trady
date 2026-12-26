package cli

import (
	"bytes"
	"encoding/json"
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
	Text     string          `json:"text"` // the words spoken in the clip; "" without a transcript
}

type sidecarCaptions struct {
	Mode   string `json:"mode"`          // burn, file or off, as asked
	Style  string `json:"style"`         // the caption style
	Burned bool   `json:"burned"`        // the captions are in the picture
	SRT    string `json:"srt,omitempty"` // the .srt's file name, in this folder
}

// sidecarPath is the path of the .json beside the clip at clipPath.
func sidecarPath(clipPath string) string {
	return strings.TrimSuffix(clipPath, filepath.Ext(clipPath)) + ".json"
}

// sidecarJSON is the sidecar of the clip at path, cut from moment m of src.
func sidecarJSON(src inventory.Source, m inventory.Moment, path string, frame media.Frame, width, height int,
	mode string, style media.Style, burned bool, srt string, segs []inventory.Segment) ([]byte, error) {
	sc := clipSidecar{
		Contract: sidecarContract, Version: Version, Clip: filepath.Base(path), Source: src.Name,
		Moment: m.ID, Title: m.Title, Category: m.Category, Score: m.Score, Picked: m.Picked,
		StartSec: m.StartSec, EndSec: m.EndSec, Frame: frame, Width: width, Height: height,
		Captions: sidecarCaptions{Mode: mode, Style: style.Name, Burned: burned},
		Text:     media.SpokenText(segs, m.StartSec, m.EndSec),
	}
	if srt != "" {
		sc.Captions.SRT = filepath.Base(srt)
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
