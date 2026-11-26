// Package semantic keeps the semantic index of notes current (P3.3): it cuts each changed note into
// deterministic chunks, embeds only chunks whose text or model changed, and writes them only if the note has not
// changed meanwhile.
package semantic

import (
	"crypto/sha256"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Chunk sizes in characters. A chunk ends at the last sentence end (. ! ? ।) or, failing that, the last space
// before maxChunk; text is never cut inside a word unless one word exceeds the limit.
const (
	targetChunk = 900
	maxChunk    = 1400
	maxChunks   = 400
)

type Chunk struct {
	Text string
	Hash [32]byte
}

// Split cuts a note into chunks. The same title and text always give the same chunks; every chunk starts with the
// title so it can be understood on its own.
func Split(title, text string) []Chunk {
	text = strings.Join(strings.Fields(text), " ")
	title = strings.Join(strings.Fields(title), " ")
	prefix := ""
	if title != "" {
		prefix = title + "\n"
	}
	var out []Chunk
	add := func(body string) {
		body = strings.TrimSpace(body)
		if body == "" && len(out) > 0 {
			return
		}
		t := prefix + body
		out = append(out, Chunk{Text: t, Hash: sha256.Sum256([]byte(t))})
	}
	if text == "" {
		if title != "" {
			add("")
		}
		return out
	}
	for text != "" && len(out) < maxChunks {
		if utf8.RuneCountInString(text) <= maxChunk {
			add(text)
			break
		}
		cut := cutPoint([]rune(text))
		r := []rune(text)
		add(string(r[:cut]))
		text = strings.TrimSpace(string(r[cut:]))
	}
	return out
}

// cutPoint prefers the last sentence end between half the target and the target, then the first sentence end up
// to the maximum, then the last space before the maximum, and only then a hard cut.
func cutPoint(r []rune) int {
	limit := min(maxChunk, len(r))
	end := func(i int) bool {
		return (r[i] == '.' || r[i] == '!' || r[i] == '?' || r[i] == '।') && (i+1 == len(r) || unicode.IsSpace(r[i+1]))
	}
	best := -1
	for i := targetChunk / 2; i < min(targetChunk, limit); i++ {
		if end(i) {
			best = i + 1
		}
	}
	if best > 0 {
		return best
	}
	for i := targetChunk; i < limit; i++ {
		if end(i) {
			return i + 1
		}
	}
	for i := limit - 1; i > targetChunk/2; i-- {
		if unicode.IsSpace(r[i]) {
			return i
		}
	}
	return limit
}
