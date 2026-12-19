package runhistory

import (
	"fmt"
	"strings"
	"unicode"
)

func neutralizeTerminalControls(value string) string {
	var output strings.Builder
	for _, character := range value {
		if character == '\n' || character == '\r' || character == '\t' || !unicode.IsControl(character) {
			output.WriteRune(character)
			continue
		}
		if character <= 0xff {
			fmt.Fprintf(&output, "\\x%02x", character)
			continue
		}
		fmt.Fprintf(&output, "\\u%04x", character)
	}
	return output.String()
}
