package cli

import (
	"runtime"
	"strings"
	"unicode"

	"github.com/sgnd/trady/internal/out"
)

// Words that stand in a printed command for a name that no quoting makes
// safe to paste (pasteQuote); the text around the command gives the name
// (nameNote, fileNote).
const (
	nameWord = "NAME"
	fileWord = "FILE"
)

// pasteGOOS is the system whose shells printed commands are for. Tests set it.
var pasteGOOS = runtime.GOOS

// shellQuote is a recording's name as one word of a command Trady prints,
// for a person to paste into a shell of this system.
func shellQuote(name string) string { return quoteOr(pasteGOOS, name, nameWord) }

// fileQuote is a path as shellQuote gives a name.
func fileQuote(path string) string { return quoteOr(pasteGOOS, path, fileWord) }

// nameNote says which name NAME stands for, as text to put after a printed
// command that has it, or "" when shellQuote wrote the name itself. An
// answer whose own text shows the name needs none.
func nameNote(name string) string { return standsFor(name, nameWord) }

// fileNote is nameNote for fileQuote.
func fileNote(path string) string { return standsFor(path, fileWord) }

func standsFor(s, word string) string {
	if _, ok := pasteQuote(pasteGOOS, s); ok {
		return ""
	}
	return " (" + word + ` is "` + pathLine(s) + `")`
}

func quoteOr(goos, s, word string) string {
	if q, ok := pasteQuote(goos, s); ok {
		return q
	}
	return word
}

// pasteQuote quotes s for the shells of goos, only when it needs it, and
// says whether it can.
//
// On Windows the word is literal in PowerShell: in single quotes, each one
// inside doubled, the curly ones too, which PowerShell reads as single
// quotes. The command prompt knows no single quotes, so a name with a
// character that means something to it (& | < > ^ %) cannot be written for
// both, nor one with a double quote, which PowerShell 5 drops, one that
// ends in a backslash, or one with a control character.
//
// Elsewhere the word is for a POSIX shell. Control characters show as text
// (out.SafeText), so a name from the store never reaches the terminal as a
// terminal command.
func pasteQuote(goos, s string) (string, bool) {
	plain := "/._-:~"
	if goos == "windows" {
		plain = `/\._-:~`
	}
	if s != "" && !strings.HasPrefix(s, "~") && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(plain, r))
	}) < 0 {
		return s, true
	}
	if goos == "windows" {
		if strings.ContainsAny(s, "&|<>^%\"") || strings.HasSuffix(s, `\`) || strings.ContainsFunc(s, unicode.IsControl) {
			return "", false
		}
		return "'" + strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019", "\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b").Replace(s) + "'", true
	}
	if strings.Contains(s, "!") { // bash and zsh read ! also inside double quotes
		return "'" + out.SafeText(strings.ReplaceAll(s, "'", `'\''`)) + "'", true
	}
	// inside double quotes \ escapes " $ ` and \, so each is escaped; a
	// name ending in \ would otherwise escape the closing quote
	return `"` + out.SafeText(strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(s)) + `"`, true
}
