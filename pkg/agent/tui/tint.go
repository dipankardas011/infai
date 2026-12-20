package tui

import (
	"fmt"
	"image/color"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
)

var sgrSequence = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)

// tintBlock lays background under every line of rendered content, padded to
// width. Styled spans end in a reset that also clears the background, so the
// tint is set again after each reset; a span with its own background keeps it.
func tintBlock(content string, width int, background color.Color) string {
	r, g, b, _ := background.RGBA()
	tint := fmt.Sprintf("\x1b[48;2;%d;%d;%dm", r>>8, g>>8, b>>8)
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		line = sgrSequence.ReplaceAllStringFunc(line, func(seq string) string {
			if clearsBackground(sgrSequence.FindStringSubmatch(seq)[1]) {
				return seq + tint
			}
			return seq
		})
		pad := strings.Repeat(" ", max(width-lipgloss.Width(line), 0))
		lines[i] = tint + line + pad + "\x1b[m"
	}
	return strings.Join(lines, "\n")
}

// clearsBackground reports whether an SGR parameter list resets everything or
// the background; the operands of a 38/48/58 colour are skipped, not read as
// codes.
func clearsBackground(params string) bool {
	codes := strings.FieldsFunc(params, func(r rune) bool { return r == ';' || r == ':' })
	if len(codes) == 0 {
		return true
	}
	for i := 0; i < len(codes); i++ {
		switch codes[i] {
		case "0", "49":
			return true
		case "38", "48", "58":
			if i+1 < len(codes) && codes[i+1] == "5" {
				i += 2
			} else if i+1 < len(codes) && codes[i+1] == "2" {
				i += 4
			}
		}
	}
	return false
}
