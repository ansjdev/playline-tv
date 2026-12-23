package logx

import "strings"

// A 3x5 block font for digits, dots and colons, so the address and the password can be read
// from across the room.
var glyphs = map[rune][5]string{
	'0': {"███", "█ █", "█ █", "█ █", "███"},
	'1': {" █ ", "██ ", " █ ", " █ ", "███"},
	'2': {"███", "  █", "███", "█  ", "███"},
	'3': {"███", "  █", " ██", "  █", "███"},
	'4': {"█ █", "█ █", "███", "  █", "  █"},
	'5': {"███", "█  ", "███", "  █", "███"},
	'6': {"███", "█  ", "███", "█ █", "███"},
	'7': {"███", "  █", " █ ", " █ ", " █ "},
	'8': {"███", "█ █", "███", "█ █", "███"},
	'9': {"███", "█ █", "███", "  █", "███"},
	'.': {" ", " ", " ", " ", "█"},
	':': {" ", "█", " ", "█", " "},
}

// Big renders s in the block font. Characters without a glyph are skipped.
func Big(s string) string {
	var rows [5]strings.Builder
	for _, r := range s {
		g, ok := glyphs[r]
		if !ok {
			continue
		}
		for i := range rows {
			rows[i].WriteString(g[i])
			rows[i].WriteString(" ")
		}
	}
	var b strings.Builder
	for i := range rows {
		b.WriteString("   ")
		b.WriteString(strings.TrimRight(rows[i].String(), " "))
		b.WriteString("\n")
	}
	return b.String()
}
