package layout

import "unicode/utf8"

// FixedWidthLine cuts fields at Unicode code point positions, preserving the
// original bytes. It reuses its offsets across lines and needs none for ASCII.
type FixedWidthLine struct {
	text    string
	prefix  int
	offsets []int
}

// Reset prepares the line for slicing.
func (l *FixedWidthLine) Reset(text string) {
	l.text, l.prefix, l.offsets = text, len(text), l.offsets[:0]
	for i := 0; i < len(text); i++ {
		if text[i] >= utf8.RuneSelf {
			l.prefix = i
			for j := range text[i:] {
				l.offsets = append(l.offsets, i+j)
			}
			l.offsets = append(l.offsets, len(text))
			break
		}
	}
}

// Field returns length characters at the zero-based start, clipped at the
// end of the line.
func (l *FixedWidthLine) Field(start, length int) string {
	end := min(start, len(l.text)) + min(length, max(0, len(l.text)-start))
	return l.text[l.byteAt(start):l.byteAt(end)]
}

func (l *FixedWidthLine) byteAt(i int) int {
	if i < l.prefix {
		return i
	}
	if len(l.offsets) != 0 && i-l.prefix < len(l.offsets) {
		return l.offsets[i-l.prefix]
	}
	return len(l.text)
}
