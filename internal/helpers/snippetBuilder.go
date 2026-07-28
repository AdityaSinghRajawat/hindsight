package helpers

import (
	"html"
	"strings"
)

type MatchSpan struct {
	Start int
	End   int
}

// BuildSnippet renders an HTML-escaped snippet of at most maxCharacters,
// wrapping match spans in <mark> tags. The window centers on the first match
// so the highlighted term is always visible.
func BuildSnippet(text string, matchSpans []MatchSpan, maxCharacters int) string {
	if maxCharacters <= 0 || text == "" {
		return ""
	}
	runes := []rune(text)
	spans := clampSpans(matchSpans, len(runes))

	windowStart, windowEnd := snippetWindow(spans, len(runes), maxCharacters)

	var builder strings.Builder
	if windowStart > 0 {
		builder.WriteString("…")
	}
	position := windowStart
	for _, span := range spans {
		if span.End <= windowStart || span.Start >= windowEnd {
			continue
		}
		start := max(span.Start, windowStart)
		end := min(span.End, windowEnd)
		builder.WriteString(html.EscapeString(string(runes[position:start])))
		builder.WriteString("<mark>")
		builder.WriteString(html.EscapeString(string(runes[start:end])))
		builder.WriteString("</mark>")
		position = end
	}
	builder.WriteString(html.EscapeString(string(runes[position:windowEnd])))
	if windowEnd < len(runes) {
		builder.WriteString("…")
	}
	return builder.String()
}

func clampSpans(matchSpans []MatchSpan, length int) []MatchSpan {
	spans := make([]MatchSpan, 0, len(matchSpans))
	for _, span := range matchSpans {
		if span.Start < 0 {
			span.Start = 0
		}
		if span.End > length {
			span.End = length
		}
		if span.Start < span.End {
			spans = append(spans, span)
		}
	}
	return spans
}

func snippetWindow(spans []MatchSpan, length int, maxCharacters int) (int, int) {
	if length <= maxCharacters {
		return 0, length
	}
	anchor := 0
	if len(spans) > 0 {
		anchor = spans[0].Start
	}
	windowStart := max(0, anchor-maxCharacters/4)
	windowEnd := min(length, windowStart+maxCharacters)
	windowStart = max(0, windowEnd-maxCharacters)
	return windowStart, windowEnd
}
