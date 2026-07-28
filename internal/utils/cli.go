package utils

import (
	"html"
	"regexp"
	"strings"

	"github.com/hindsight-app/hindsight/internal/config"
)

// ExitCodeForError maps a daemon error code to a distinct CLI exit code so
// scripts can branch on the failure class. It takes the typed code rather than
// the error itself, keeping utils free of any transport-package import; the
// CLI unwraps the RemoteError and passes its code.
func ExitCodeForError(errCode config.CustomErrorCode) int {
	switch errCode {
	case config.GetErrCodeBadRequest():
		return 2
	case config.GetErrCodeRecordNotFound():
		return 3
	case config.GetErrCodeConflict():
		return 4
	case config.GetErrCodeUnavailable():
		return 5
	case config.GetErrCodePayloadTooLarge():
		return 6
	case config.GetErrCodeRequestTimeout():
		return 7
	default:
		return 1
	}
}

var highlightMarkupPattern = regexp.MustCompile(`</?mark>`)

// StripHighlightMarkup turns an HTML snippet with <mark> highlight spans into
// plain, single-spaced text for terminal display.
func StripHighlightMarkup(snippetHTML string) string {
	withoutTags := highlightMarkupPattern.ReplaceAllString(snippetHTML, "")
	unescaped := html.UnescapeString(withoutTags)
	return strings.Join(strings.Fields(unescaped), " ")
}
