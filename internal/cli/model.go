package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/sgnd/trady/internal/home"
	"github.com/sgnd/trady/internal/media"
	"github.com/sgnd/trady/internal/out"
)

// model is a whisper model trady knows: its file, its exact size and its
// SHA-256, so a file a person downloaded is checked before trady uses it.
type model struct {
	Name    string `json:"name"`
	File    string `json:"file"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Licence string `json:"licence"`
	Source  string `json:"source"`
}

const (
	modelFiles = modelHome + "/resolve/main/"
	modelURL   = modelFiles + media.DefaultModel
)

// models are the models trady knows, the default first. The size and the
// SHA-256 of each are the ones its publisher gives: the lines "size" and
// "oid sha256" of modelHome/raw/main/FILE, on the page the whisper.cpp
// project names in its models/README.md. A model joins only with both.
var models = []model{
	{Name: "base", File: media.DefaultModel, Size: 147951465,
		SHA256:  "60ed5bc3dd14eea856493d334349b405782ddcaf0028d4b5df4088345fba2efe",
		Licence: "MIT", Source: modelURL},
	{Name: "small", File: "ggml-small.bin", Size: 487601967,
		SHA256:  "1be3a9b2063867b937e64e2ec7483364a79917e157fa98c5d94b5c1fffea987b",
		Licence: "MIT", Source: modelFiles + "ggml-small.bin"},
	{Name: "medium", File: "ggml-medium.bin", Size: 1533763059,
		SHA256:  "6c14d5adee5f86394037b4e4e8b59f1673b6cee10e3cf0b11bbdbee79c156208",
		Licence: "MIT", Source: modelFiles + "ggml-medium.bin"},
}

// useModel says how a transcript comes to use model m at path, "" for the
// default model, which it uses when TRADY_WHISPER_MODEL is not set.
func useModel(m model, path string) string {
	if m.File == media.DefaultModel {
		return ""
	}
	return "a transcript uses this model once you set TRADY_WHISPER_MODEL to " + fileQuote(path) + fileNote(path)
}

func findModel(name string) (model, bool) {
	i := slices.IndexFunc(models, func(m model) bool { return m.Name == name })
	if i < 0 {
		return model{}, false
	}
	return models[i], true
}

func modelNames() string {
	var names []string
	for _, m := range models {
		names = append(names, m.Name)
	}
	return strings.Join(names, ", ")
}

// modelsDir is TRADY_HOME/models, where `model install` puts a model.
func modelsDir() (string, error) {
	h, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, "models"), nil
}

// downloadCommands are what a person runs to get model m here: download it
// to the current folder, then let trady check and copy it.
func downloadCommands(m model, goos string) []string {
	curl := "curl"
	if goos == "windows" {
		curl = "curl.exe" // the PowerShell alias curl is another program
	}
	return []string{
		curl + " -fL -o " + m.File + " " + m.Source,
		"trady model install " + m.Name + " --from " + m.File,
	}
}

// modelRow is one model as `model list` and `doctor` show it. Found means
// a file of the right size is there; `model test` checks its checksum.
type modelRow struct {
	Name  string   `json:"name"`
	Found bool     `json:"found"`
	Path  string   `json:"path"`
	Note  string   `json:"note,omitempty"`
	Next  []string `json:"next,omitempty"`
	idle  bool     // no transcript uses it: another model is in use
}

func modelRows() []modelRow {
	var rows []modelRow
	dir, err := modelsDir()
	if err != nil {
		dir = filepath.Join("~", ".trady", "models")
	}
	custom := os.Getenv("TRADY_WHISPER_MODEL")
	known := false // TRADY_WHISPER_MODEL names a model of the table
	for _, m := range models {
		r := modelRow{Name: m.Name, Path: filepath.Join(dir, m.File)}
		inUse := custom != "" && filepath.Clean(custom) == r.Path
		known = known || inUse
		r.idle = !inUse && (custom != "" || m.File != media.DefaultModel)
		fi, err := os.Stat(r.Path)
		switch {
		case err != nil:
			r.Next = downloadCommands(m, runtime.GOOS)
		case fi.Size() != m.Size:
			r.Note = fmt.Sprintf("the file is %d bytes, not %d: it is not this model", fi.Size(), m.Size)
			r.Next = downloadCommands(m, runtime.GOOS)
		default:
			r.Found = true
		}
		use := ""
		switch {
		case inUse:
			use = "TRADY_WHISPER_MODEL names it, so a transcript uses it"
		case m.File != media.DefaultModel:
			use = "larger than base, more accurate and slower; " + useModel(m, r.Path)
		case custom != "":
			use = "Trady uses TRADY_WHISPER_MODEL in its place"
		}
		r.Note = joinNotes([]string{r.Note, use})
		rows = append(rows, r)
	}
	if custom != "" && !known {
		r := modelRow{Name: "custom", Path: custom, Note: "named by TRADY_WHISPER_MODEL; Trady has no checksum for it"}
		if media.RelativePath(media.ModelEnv) {
			r.Note = "TRADY_WHISPER_MODEL is not an absolute path, so no transcript uses it: set it to the whole path of the file"
		} else if fi, err := os.Stat(custom); err == nil && !fi.IsDir() {
			r.Found = true
		} else {
			r.Note = "TRADY_WHISPER_MODEL names a file that is not there"
		}
		rows = append(rows, r)
	}
	return rows
}

type modelListData struct {
	Models []modelRow `json:"models"`
}

func (d modelListData) Text() string {
	var b strings.Builder
	for _, r := range d.Models {
		state := "missing"
		if r.Found {
			state = "found"
		}
		fmt.Fprintf(&b, "%-8s %-8s %s\n", r.Name, state, pathLine(r.Path))
		if r.Note != "" {
			fmt.Fprintf(&b, "  note: %s\n", pathLine(r.Note))
		}
		for _, n := range r.Next {
			fmt.Fprintf(&b, "  next: %s\n", n)
		}
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func modelList(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	out.P.Print(modelListData{Models: modelRows()})
	return 0
}

type modelTestRow struct {
	Name  string `json:"name"`
	Works bool   `json:"works"`
	Path  string `json:"path"`
	Note  string `json:"note,omitempty"`
}

type modelTestData struct {
	Models []modelTestRow `json:"models"`
}

func (d modelTestData) Text() string {
	var b strings.Builder
	for _, r := range d.Models {
		state := "checksum matches"
		if !r.Works {
			state = r.Note
		}
		fmt.Fprintf(&b, "%-8s %s: %s\n", r.Name, state, pathLine(r.Path))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// modelTest checks that each model named is there and has its SHA-256.
// With none named it checks base and every larger model that is there. A missing one is MODEL_MISSING
// (exit 3), a wrong one MODEL_CHECKSUM_MISMATCH (exit 1).
func modelTest(c call) int {
	dir, err := modelsDir()
	if err != nil {
		return c.fail(err)
	}
	var list []model
	if len(c.pos) == 0 {
		for _, m := range models {
			if _, err := os.Stat(filepath.Join(dir, m.File)); err == nil || m.File == media.DefaultModel {
				list = append(list, m)
			}
		}
	} else {
		for _, name := range c.pos {
			m, ok := findModel(name)
			if !ok {
				return c.fail(c.usage("Trady knows no model %q; it knows %s", name, modelNames()))
			}
			list = append(list, m)
		}
	}
	d := modelTestData{Models: []modelTestRow{}}
	var missing, wrong []string
	for _, m := range list {
		r := modelTestRow{Name: m.Name, Path: filepath.Join(dir, m.File)}
		sum, err := fileSHA256(r.Path, m.Size)
		switch {
		case errors.Is(err, os.ErrNotExist):
			r.Note = "not on this computer"
			missing = append(missing, m.Name)
		case err != nil:
			r.Note = err.Error()
			wrong = append(wrong, m.Name)
		case sum != m.SHA256:
			r.Note = "the checksum does not match: it is not this model, or the download broke"
			wrong = append(wrong, m.Name)
		default:
			r.Works = true
		}
		d.Models = append(d.Models, r)
	}
	switch {
	case len(missing) > 0:
		return out.P.FailData(errc(codeModelMissing, "model %s is not on this computer", missing[0]).
			WithHint("`trady model install "+missing[0]+"` shows how to get it"), d)
	case len(wrong) > 0:
		return out.P.FailData(errc(codeModelChecksumMismatch, "model %s does not have the checksum Trady knows", wrong[0]).
			WithHint("get it again: `trady model install "+wrong[0]+"` shows how"), d)
	}
	out.P.Print(d)
	return 0
}

// fileSHA256 is the SHA-256 of the file at path, which must be size bytes.
func fileSHA256(path string, size int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() || fi.Size() != size {
		return "", fmt.Errorf("the file is %d bytes, not %d: it is not this model", fi.Size(), size)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// modelInfo is what `model install NAME` says without --from.
type modelInfo struct {
	model
	Path     string   `json:"path"`
	Commands []string `json:"commands"`
	Note     string   `json:"note,omitempty"` // how a transcript comes to use it; none for base
}

func (d modelInfo) Text() string {
	text := fmt.Sprintf("whisper model %s (%s)\nsource: %s\nsize: %d bytes\nsha256: %s\nlicence: %s\nto get it, run:\n  %s\nit is checked and copied to %s, at most %d bytes\ntrady downloads nothing itself",
		d.Name, d.File, d.Source, d.Size, d.SHA256, d.Licence, strings.Join(d.Commands, "\n  "), pathLine(d.Path), d.Size)
	if d.Note != "" {
		text += "\nnote: " + d.Note
	}
	return text
}

// modelCopied is what `model install NAME --from FILE` did.
type modelCopied struct {
	Name   string `json:"name"`
	From   string `json:"from"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`  // the most it writes: the model's size, from trady's own list
	Action string `json:"action"` // copied, replaced, unchanged
	Note   string `json:"note,omitempty"`
	dryRun bool
}

func (d modelCopied) Text() string {
	s := map[string]string{"copied": "copied", "replaced": "replaced", "unchanged": "already has"}[d.Action]
	if d.dryRun && d.Action != "unchanged" {
		s = "would " + map[string]string{"copied": "copy", "replaced": "replace"}[d.Action]
	}
	text := fmt.Sprintf("%s model %s: %s\nchecksum matches: %s\nwrites at most %d bytes, in the models folder %s", s, d.Name, pathLine(d.Path), d.SHA256, d.Bytes, pathLine(filepath.Dir(d.Path)))
	if d.Note != "" {
		text += "\nnote: " + d.Note
	}
	return text
}

// modelInstall says where model NAME comes from and the commands that get
// it here. With --from FILE it checks the file a person downloaded against
// the model's size and SHA-256 and copies it into the models folder
// (0600); a wrong file is refused and nothing is copied. Anyone may run it:
// the size and checksum come from trady's own list.
func modelInstall(c call) int {
	if err := c.want("NAME"); err != nil {
		return c.fail(err)
	}
	m, ok := findModel(c.pos[0])
	if !ok {
		return c.fail(out.Usage("Trady knows no model %q; it knows %s", c.pos[0], modelNames()).WithHint(largerModel))
	}
	dry := c.on("--dry-run")
	dir, err := modelsDir()
	if err != nil {
		return c.fail(errc(codeNoFolder, "cannot find Trady's home folder: %v", pathLine(err.Error())))
	}
	target := filepath.Join(dir, m.File)
	if dry {
		out.P.DryRun()
	}
	from := c.vals["--from"]
	if from == "" {
		if c.on("--overwrite") {
			return c.fail(c.usage("--overwrite goes with --from FILE"))
		}
		out.P.Print(modelInfo{model: m, Path: target, Commands: downloadCommands(m, runtime.GOOS), Note: useModel(m, target)})
		return 0
	}
	d, e := copyModel(m, from, target, c.on("--overwrite"), dry)
	if e != nil {
		return c.fail(e)
	}
	d.Note = useModel(m, target)
	switch custom := os.Getenv("TRADY_WHISPER_MODEL"); {
	case custom != "" && filepath.Clean(custom) == target:
		d.Note = "TRADY_WHISPER_MODEL names it, so a transcript uses it"
	case custom != "" && d.Note == "":
		d.Note = "TRADY_WHISPER_MODEL is set, so Trady uses that file in place of this one"
	}
	out.P.Print(d)
	return 0
}

// copyModel checks the file at from against m and copies it to target. The
// checksum is of the bytes copied, not of a second read, and the copy takes
// the target's name only once it is whole. The command line says what is
// wrong with the file; over MCP every file that is not the model gets one
// answer.
func copyModel(m model, from, target string, overwrite, dry bool) (modelCopied, *out.Error) {
	abs, err := filepath.Abs(from)
	if err != nil {
		return modelCopied{}, errc(codeFileNotFound, "%v", pathLine(err.Error()))
	}
	// m.Size and m.SHA256 come from trady's own model list, never from the
	// file or anything beside it, so only a listed model is copied in
	d := modelCopied{Name: m.Name, From: abs, Path: target, SHA256: m.SHA256, Bytes: m.Size, Action: "copied", dryRun: dry}
	mismatch := func(what string) *out.Error {
		if overMCP {
			return errc(codeModelChecksumMismatch, "%s cannot be used as model %s: it is missing, is not a regular file, or is not that model; nothing was copied", pathLine(abs), m.Name).
				WithHint("check the path, or download the model again: `trady model install " + m.Name + "` shows the command")
		}
		return errc(codeModelChecksumMismatch, "%s is not model %s: %s; nothing was copied", pathLine(abs), m.Name, what).
			WithHint("download it again: `trady model install " + m.Name + "` shows the command")
	}
	fi, err := os.Stat(abs) // a link to the file is followed
	switch {
	case overMCP:
		// checked whole before the target is looked at, so no later answer
		// tells one wrong file from another
		if err != nil || !fi.Mode().IsRegular() {
			return d, mismatch("")
		}
		if sum, err := fileSHA256(abs, m.Size); err != nil || sum != m.SHA256 {
			return d, mismatch("")
		}
	case err == nil && fi.IsDir():
		return d, errc(codeFileNotFound, "%s is a folder, not the model file", pathLine(abs)).
			WithHint("give the path of the model file you downloaded")
	case err != nil || !fi.Mode().IsRegular():
		return d, errc(codeFileNotFound, "no file at %s", pathLine(abs)).
			WithHint("give the path of the model file you downloaded")
	}
	if fi.Size() != m.Size {
		return d, mismatch(fmt.Sprintf("it is %d bytes, the model %d", fi.Size(), m.Size))
	}
	if sum, err := fileSHA256(target, m.Size); err == nil && sum == m.SHA256 {
		d.Action = "unchanged"
		return d, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		if !overwrite {
			return d, errc(codeFileExists, "%s is there already and is not model %s", pathLine(target), m.Name).
				WithHint("replace it with `trady model install " + m.Name + " --from " + fileQuote(from) + " --overwrite`" + fileNote(from))
		}
		d.Action = "replaced"
	}
	if dry {
		sum, err := fileSHA256(abs, m.Size)
		if err != nil {
			return d, errc(codeFileNotFound, "%v", pathLine(err.Error()))
		}
		if sum != m.SHA256 {
			return d, mismatch("its checksum is " + sum)
		}
		return d, nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return d, errc(codeWriteFailed, "%v", pathLine(err.Error()))
	}
	sum, err := copyChecked(abs, target, m.Size, m.SHA256)
	if err != nil {
		return d, errc(codeWriteFailed, "%v", pathLine(err.Error()))
	}
	if sum != m.SHA256 {
		return d, mismatch("its checksum is " + sum)
	}
	return d, nil
}

// copyChecked copies size bytes from src to a temporary file beside dst
// (0600), hashing what it copies, and renames it to dst only when the
// checksum is want. It returns the checksum, and leaves dst alone when it
// differs.
func copyChecked(src, dst string, size int64, want string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-model-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) // nothing to remove once it was renamed
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(in, size+1))
	if err == nil && n != size {
		err = fmt.Errorf("%s changed while Trady read it", src)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if sum != want {
		return sum, nil
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return "", err
	}
	return sum, os.Rename(tmp.Name(), dst)
}
