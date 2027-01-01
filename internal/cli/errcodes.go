package cli

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/link"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/store"
)

// errorCode is one row of the catalogue `trady schema` prints: a code trady
// gives, its exit code, what it means and the usual next step. A code is
// <SUBJECT>_<OUTCOME>, and the outcome decides the exit code as in komando
// (checkCodes). A code is never renamed once released.
type errorCode struct {
	Code    string `json:"code"`
	Exit    int    `json:"exit"`
	Meaning string `json:"meaning"`
	Hint    string `json:"hint"`
}

const (
	codeUsage                  = "USAGE"
	codeNeedsPerson            = "NEEDS_PERSON"
	codeConfirmRequired        = "CONFIRM_REQUIRED"
	codeError                  = "ERROR"
	codeSourceNotFound         = "SOURCE_NOT_FOUND"
	codeSourceExists           = "SOURCE_EXISTS"
	codeFileNotFound           = "FILE_NOT_FOUND"
	codeFileUnsupported        = "FILE_UNSUPPORTED"
	codeTranscriptNotFound     = "TRANSCRIPT_NOT_FOUND"
	codeMomentNotFound         = "MOMENT_NOT_FOUND"
	codeEngineMissing          = "ENGINE_MISSING"
	codeModelMissing           = "MODEL_MISSING"
	codeRenderFailed           = "RENDER_FAILED"
	codeStoreLocked            = "STORE_LOCKED"
	codeStoreKeyFailed         = "STORE_KEY_FAILED"
	codeStoreKeyExists         = "STORE_KEY_EXISTS"
	codeStorePassphraseInvalid = "STORE_PASSPHRASE_INVALID"
	codeStoreNewer             = "STORE_NEWER"
	codeStoreMigrationFailed   = "STORE_MIGRATION_FAILED"
	codeStoreDamaged           = "STORE_DAMAGED"
	codeStoreBusy              = "STORE_BUSY"
	codeSourceBusy             = "SOURCE_BUSY"
	codeRunNotFound            = "RUN_NOT_FOUND"
	codeRunWaitTimeout         = "RUN_WAIT_TIMEOUT"
	codeRunBusy                = "RUN_BUSY"
	codeRunProcessMissing      = "RUN_PROCESS_MISSING"
	codeRunStartFailed         = "RUN_START_FAILED"
	codeRunStopFailed          = "RUN_STOP_FAILED"
	codeRunStopped             = "RUN_STOPPED"
	codeEngineFailed           = "ENGINE_FAILED"
	codeModelChecksumMismatch  = "MODEL_CHECKSUM_MISMATCH"
	codeFileExists             = "FILE_EXISTS"
	codeStyleNotFound          = "STYLE_NOT_FOUND"
	codeStyleInvalid           = "STYLE_INVALID"
	codeFrameUnsupported       = "FRAME_UNSUPPORTED"
	codeHeadingUnsupported     = "HEADING_UNSUPPORTED"
	codeNoFolder               = "NO_FOLDER"
	codeWriteFailed            = "WRITE_FAILED"
	codeChatInvalid            = "CHAT_INVALID"
	codeSubtitleInvalid        = "SUBTITLE_INVALID"
	codeLinkInvalid            = "LINK_INVALID"
	codeLinksOnRequired        = "LINKS_ON_REQUIRED"
	codeLinkFetchFailed        = "LINK_FETCH_FAILED"
)

var errorCodes = []errorCode{
	{codeUsage, out.ExitUsage, "a command, flag or argument is wrong", out.UsageHint},
	{codeFrameUnsupported, out.ExitUsage, "the recording has no picture, so it cannot be cut in a vertical frame", "cut it in its own frame with `--frame original`"},
	{codeHeadingUnsupported, out.ExitUsage, "the recording has no picture, so its clips cannot get a heading", "cut it without --heading, --heading-text and --heading-for"},
	{codeStyleInvalid, out.ExitUsage, "the style file of --style is not one Trady reads: not JSON, a key Trady does not know, or a value out of its range", "the message names the key; `trady style export highlight --to FILE` writes a file to start from; see docs/features/captions.md#style-files"},
	{codeChatInvalid, out.ExitUsage, "the chat file of --chat is larger than 1 GiB, or none of its lines is a chat message in a form Trady reads", "give yt-dlp's live_chat.json, or a text file with one message a line that starts with its time (12.5 or 0:01:23); see docs/features/clips.md#signals"},
	{codeSubtitleInvalid, out.ExitUsage, "the file of --from is no subtitle file Trady reads: no cue with times, text that is not UTF-8 or UTF-16, larger than 16 MiB, too many cues, or no spoken text within the recording", "give an .srt or .vtt file saved as UTF-8; see docs/features/captions.md#use-a-subtitle-file"},
	{codeLinkInvalid, out.ExitUsage, "the link is not one Trady takes: only an http or https link to one YouTube or TikTok video, with no user name, password, port or IP address, in plain ASCII and at most 2048 bytes", "give a link such as https://www.youtube.com/watch?v=ID, https://youtu.be/ID or https://www.tiktok.com/@user/video/ID; see docs/features/links.md"},
	{codeFileUnsupported, out.ExitUsage, "ffprobe read the file and it is no recording: it cannot read it as video or audio, or the file has no sound and no picture", "give a video or audio file; `ffprobe FILE` shows what is in it"},
	{codeSourceNotFound, out.ExitNotFound, "no recording in Trady's list has that name", "see the names with `trady source list`"},
	{codeFileNotFound, out.ExitNotFound, "the path is not a file Trady can read", "give the path of a video or audio file"},
	{codeTranscriptNotFound, out.ExitNotFound, "the recording has no transcript yet", "make one with `trady transcript create NAME`"},
	{codeMomentNotFound, out.ExitNotFound, "the recording has no moment with that ID", "see the IDs with `trady moment list NAME`"},
	{codeStyleNotFound, out.ExitNotFound, "Trady has no caption style with that name", "see the styles with `trady style list`, or give a style file (a path ending in .json)"},
	{codeEngineMissing, out.ExitNotFound, "a program the command needs (ffmpeg, ffprobe, whisper-cli or yt-dlp) is not installed", "`trady engine install NAME` shows the command that installs it"},
	{codeModelMissing, out.ExitNotFound, "the whisper model, or the voice detection model of --voice-detection, is not on this computer", "`trady model install base` shows how to get the whisper model; for the other see docs/features/captions.md#voice-detection"},
	{codeRunNotFound, out.ExitNotFound, "this command on this recording has no run with that ID", "see every run with `trady status`"},
	{codeRunProcessMissing, out.ExitNotFound, "the run is not running: it ended, or its worker ended without a result", "`--attach ID` reads how it ended; run the command again to start a new run"},
	{codeRunWaitTimeout, out.ExitTimeout, "the run still runs after --wait", "it is still running: `--attach ID --offset N` (next_from) reads on"},
	{codeFileExists, out.ExitConflict, "a file is where Trady would write, and Trady may not replace it", "give another place, or add --overwrite to replace a file Trady made"},
	{codeSourceExists, out.ExitConflict, "a recording with that name is in Trady's list already", "give it another name: `trady source add NAME PATH`"},
	{codeSourceBusy, out.ExitConflict, "a run of the recording is still going", "wait for it, or stop it: `trady status` shows it"},
	{codeRunBusy, out.ExitConflict, "the run is still running, so it cannot be removed", "stop it first with `--attach ID --stop`"},
	{codeNeedsPerson, out.ExitPolicy, "only a person may run this, in their own terminal", out.NeedsPersonHint},
	{codeLinksOnRequired, out.ExitPolicy, "links are off: Trady adds a link only after a person turned links on at a terminal", "a person runs `trady config set links on` in their own terminal (an AI agent asks the user); see docs/features/links.md"},
	{codeConfirmRequired, out.ExitPolicy, "an AI agent asked to remove more than 3 items at once", "check with --dry-run, ask the user; once they agree, run it again with --yes"},
	{codeEngineFailed, out.ExitError, "a program Trady needs is there but does not answer, or is older than Trady runs (a whisper-cli without --vad for --voice-detection, a yt-dlp before " + link.Floor + ", or on Windows a yt-dlp that is not an .exe)", "install it again: `trady engine install NAME` shows how"},
	{codeModelChecksumMismatch, out.ExitError, "the model file is not the model Trady knows: its size or SHA-256 differs, or, over MCP, its path is missing or not a regular file; nothing was copied", "download it again: `trady model install NAME` shows the command"},
	{codeLinkFetchFailed, out.ExitError, "yt-dlp did not fetch the video within Trady's limits (one video, at most 4 hours, 4 GiB and 60 minutes, a file type Trady takes), or failed; nothing was added and its folder was removed", "read the message and `data.engine_output`; `trady engine test yt-dlp` checks yt-dlp"},
	{codeRenderFailed, out.ExitError, "some or all clips were not cut", "see why each clip failed with `trady clip list NAME`"},
	{codeRunStartFailed, out.ExitError, "the worker process of the run did not start", "check this computer with `trady doctor`, then run it again"},
	{codeRunStopFailed, out.ExitError, "the run did not stop", "see it with `trady status`"},
	{codeRunStopped, out.ExitError, "the run was stopped with --stop before it ended", "run the command again to start a new run"},
	{codeStoreLocked, out.ExitError, "the store's key is a passphrase, and TRADY_VAULT_PASS is not set", "the person who set the passphrase exports TRADY_VAULT_PASS in the shell that runs Trady (an AI agent asks the user; it never sees the passphrase)"},
	{codeStorePassphraseInvalid, out.ExitUsage, "a new store takes as its passphrase only 256 random bits as a generator writes them (64 hex, 43 base64url or 52 base32 characters), never one a person makes up", "make one with `openssl rand -hex 32`, keep it in a password manager, and export it as TRADY_VAULT_PASS; or unset TRADY_VAULT_PASS, and Trady keeps a random key in the keychain or in store.key"},
	{codeStoreKeyExists, out.ExitConflict, "the macOS keychain holds a store key for this home, but the home has no store, and a new store would replace that key", "put back the store.db that key opens; to start a new store instead, remove that keychain item yourself (the stores it opens then never open again), or set TRADY_KEYCHAIN=off; see docs/features/store.md"},
	{codeStoreKeyFailed, out.ExitError, "the store's key is missing, too short, or does not open the store", "check the store and its key with `trady doctor`"},
	{codeStoreNewer, out.ExitError, "a newer Trady wrote the store", "install the newest Trady, then run it again: `trady version` shows this one"},
	{codeStoreDamaged, out.ExitError, "store.db was changed outside Trady, or is damaged, so Trady does not read it; nothing was changed", "put back a copy of store.db you trust (store.db.v<N>.bak, or your own backup); see docs/features/store.md"},
	{codeStoreMigrationFailed, out.ExitError, "a store an older Trady wrote could not be brought to this version; nothing was changed", "check the store with `trady doctor`, then run it again"},
	{codeStoreBusy, out.ExitConflict, "another Trady process held the store for 30 seconds", "see what runs with `trady status`, then run it again"},
	{codeNoFolder, out.ExitError, "Trady cannot find the folder to install into", "set HOME, or run it from the project folder"},
	{codeWriteFailed, out.ExitError, "a file could not be written", "check that you may write to the folder the message names"},
	{codeError, out.ExitError, "a failure with no more specific code", out.ErrorHint},
}

var catalog = func() map[string]errorCode {
	m := map[string]errorCode{}
	for _, e := range errorCodes {
		m[e.Code] = e
	}
	return m
}()

// errc is an error with a code from the catalogue, its exit code and its
// usual hint; WithHint gives a more exact hint. A code missing from the
// catalogue is a bug in trady, so it panics.
func errc(code, format string, a ...any) *out.Error {
	row, ok := catalog[code]
	if !ok {
		panic("trady: error code " + code + " is not in errcodes.go")
	}
	return out.Errf(row.Exit, code, row.Hint, format, a...)
}

// storeErr gives the failures of the store their codes. Any other error
// is left as it is, and prints as ERROR.
func storeErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrLocked):
		return errc(codeStoreLocked, "%v", pathLine(err.Error()))
	case errors.Is(err, store.ErrKeyExists):
		return errc(codeStoreKeyExists, "%v", pathLine(err.Error()))
	case errors.Is(err, store.ErrPassphraseForm):
		return errc(codeStorePassphraseInvalid, "%v", pathLine(err.Error()))
	case errors.Is(err, store.ErrKey), errors.Is(err, sealdb.ErrWrongKey):
		return errc(codeStoreKeyFailed, "%v", pathLine(err.Error()))
	case errors.Is(err, store.ErrNewerStore), errors.Is(err, sealdb.ErrNewerFormat):
		return errc(codeStoreNewer, "%v", pathLine(err.Error()))
	case errors.Is(err, sealdb.ErrTampered):
		return errc(codeStoreDamaged, "%v", pathLine(err.Error()))
	case errors.Is(err, inventory.ErrUpgrade):
		return errc(codeStoreMigrationFailed, "%v", pathLine(err.Error()))
	case errors.Is(err, store.ErrBusy):
		return errc(codeStoreBusy, "%v", pathLine(err.Error()))
	}
	return err
}

func isNotFound(err error) bool { return errors.Is(err, sealdb.ErrNotFound) }

// sourceErr is the error of looking up the recording NAME.
func sourceErr(name string, err error) error {
	if isNotFound(err) {
		return errc(codeSourceNotFound, "no recording named %q", name)
	}
	return storeErr(err)
}

// outcomeExit is komando's exit code for each outcome word (S-8.2). An
// outcome not listed is a failure on this computer, exit 1: trady has no
// server, so FAILED is exit 1 here, not komando's 5 (spec exception E6).
var outcomeExit = map[string]int{
	"NOT_FOUND": out.ExitNotFound, "MISSING": out.ExitNotFound,
	"EXISTS": out.ExitConflict, "IN_USE": out.ExitConflict, "CONFLICT": out.ExitConflict,
	"BUSY": out.ExitConflict, "CHANGED": out.ExitConflict,
	"INVALID": out.ExitUsage, "UNSUPPORTED": out.ExitUsage,
	"REQUIRED": out.ExitPolicy,
	"TIMEOUT":  out.ExitTimeout,
}

// codeExits are komando's codes that are not <SUBJECT>_<OUTCOME>.
var codeExits = map[string]int{codeUsage: out.ExitUsage, codeNeedsPerson: out.ExitPolicy}

var codeShape = regexp.MustCompile(`^[A-Z]+(_[A-Z]+)*$`)

// checkCodes lists every way the catalogue breaks komando's rules for
// error codes: the shape of a code, one row per code, and the exit code
// its outcome word gives.
func checkCodes(rows []errorCode) []string {
	var bad []string
	seen := map[string]bool{}
	for _, r := range rows {
		if !codeShape.MatchString(r.Code) {
			bad = append(bad, fmt.Sprintf("%s: a code is upper-case words joined by _", r.Code))
		}
		if seen[r.Code] {
			bad = append(bad, r.Code+": listed twice")
		}
		seen[r.Code] = true
		if r.Meaning == "" || r.Hint == "" {
			bad = append(bad, r.Code+": no meaning or no hint")
		}
		want, ok := codeExits[r.Code]
		if !ok {
			want = out.ExitError
			for outcome, exit := range outcomeExit {
				if strings.HasSuffix(r.Code, "_"+outcome) {
					want = exit
				}
			}
		}
		if r.Exit != want {
			bad = append(bad, fmt.Sprintf("%s: exit %d, but its outcome gives exit %d", r.Code, r.Exit, want))
		}
	}
	return bad
}
