// Package filenames turns note titles into file and folder names, following
// docs/files-contract.md section 3. The TypeScript mirror is web/src/files/names.ts;
// both are checked against testdata/names.json.
package filenames

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// maxNameBytes leaves room for " (12)" and ".md" within the 255-byte file name limit.
const maxNameBytes = 200

const forbidden = `/\:*?"<>|`

// Name returns the base name (without ".md") for a note title. needsTitle reports whether the
// name differs from the title, in which case the exact title must be written to front matter.
func Name(title string) (name string, needsTitle bool) {
	s := trim(replaceForbidden(norm.NFC.String(title)))
	if s == "" {
		s = "Untitled"
	}
	if reservedDevice(s) {
		s += " (note)"
	} else if asciiUpper(s) == "_ATTACHMENTS" {
		s += " (note)"
	}
	if len(s) > maxNameBytes {
		cut := maxNameBytes
		for !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = trim(s[:cut])
		if s == "" {
			s = "Untitled"
		}
	}
	return s, s != title
}

// Key is the collision key for sibling names: NFC, then lowercase. strings.ToLower applies
// simple case mapping per rune; nameKey in web/src/files/names.ts matches it exactly.
func Key(name string) string {
	return strings.ToLower(norm.NFC.String(name))
}

// Unique returns name when no sibling collides with it under Key, otherwise the first
// " (n)" suffix (n >= 2) that does not collide.
func Unique(name string, siblings []string) string {
	taken := make(map[string]bool, len(siblings))
	for _, s := range siblings {
		taken[Key(s)] = true
	}
	if !taken[Key(name)] {
		return name
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s (%d)", name, n)
		if !taken[Key(candidate)] {
			return candidate
		}
	}
}

func replaceForbidden(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(forbidden, r) {
			return '-'
		}
		return r
	}, s)
}

// trim removes leading dots and trailing spaces and dots.
func trim(s string) string {
	return strings.TrimRight(strings.TrimLeft(s, "."), " .")
}

// reservedDevice reports whether the part before the first dot is a Windows device name.
func reservedDevice(s string) bool {
	base, _, _ := strings.Cut(asciiUpper(s), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		return base[3] >= '1' && base[3] <= '9'
	}
	return false
}

// asciiUpper upper-cases ASCII letters only, so the reserved-name checks are the same on both sides.
func asciiUpper(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r - ('a' - 'A')
		}
		return r
	}, s)
}
