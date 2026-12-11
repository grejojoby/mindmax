package notefile

import "bytes"

// HasMergeConflict recognizes unresolved Git markers at the start of a line,
// excluding fenced code examples and incomplete marker sequences.
func HasMergeConflict(src []byte) bool {
	var fence byte
	var width, state int
	for line := range bytes.SplitSeq(src, []byte("\n")) {
		line = bytes.TrimSuffix(line, []byte("\r"))
		trimmed := bytes.TrimLeft(line, " ")
		if len(line)-len(trimmed) <= 3 && len(trimmed) >= 3 && (trimmed[0] == 96 || trimmed[0] == '~') {
			n := 1
			for n < len(trimmed) && trimmed[n] == trimmed[0] {
				n++
			}
			if n >= 3 && fence == 0 {
				fence, width = trimmed[0], n
				continue
			}
			if fence == trimmed[0] && n >= width && len(bytes.TrimSpace(trimmed[n:])) == 0 {
				fence = 0
				continue
			}
		}
		if fence != 0 {
			continue
		}
		switch {
		case bytes.HasPrefix(line, []byte("<<<<<<< ")):
			state = 1
		case state == 1 && bytes.Equal(line, []byte("=======")):
			state = 2
		case state == 2 && bytes.HasPrefix(line, []byte(">>>>>>> ")):
			return true
		}
	}
	return false
}
