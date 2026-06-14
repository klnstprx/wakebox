// Package qr renders QR codes for the factory provisioning flow. The only
// payload we ever encode is the device setup URL (…/setup?id=…&pair=…), which
// the operator prints onto the device label. The actual QR bit-matrix comes
// from rsc.io/qr (Reed-Solomon ECC, masking, version selection — not something
// to hand-roll); this package owns only the two renderings we need: a
// terminal preview for instant verification in the provisioning session, and
// a resolution-independent SVG for the printed sticker.
package qr

import (
	"fmt"
	"strings"

	"rsc.io/qr"
)

// quietZone is the mandatory light border around a QR symbol, in modules. The
// spec requires 4; scanners rely on it to find the code, so we never trim it.
const quietZone = 4

// Encode builds a QR code for s at error-correction level M. Level M recovers
// from ~15% damage — a sensible margin for a small printed sticker that may
// get scuffed, without inflating the symbol the way Q/H would.
func Encode(s string) (*qr.Code, error) {
	c, err := qr.Encode(s, qr.M)
	if err != nil {
		return nil, fmt.Errorf("encode qr: %w", err)
	}
	return c, nil
}

// ANSI select-graphic-rendition codes for a pure-white background (256-color
// index 231) and pure-black foreground (index 16). Using both guarantees the
// printed polarity (dark modules dark, quiet zone light) regardless of the
// terminal's own color theme — a scanner pointed at the screen sees a normal
// QR, not a theme-inverted one.
const (
	ansiBlackOnWhite = "\033[48;5;231;38;5;16m"
	ansiReset        = "\033[0m"
)

// Terminal renders c as scannable text using Unicode half-block glyphs so each
// character cell carries two vertical modules — this keeps the code roughly
// square on a terminal (where cells are ~2:1 tall) instead of doubly stretched.
// The full quiet zone is included. When color is true each line is wrapped in
// ANSI black-on-white so it scans under any terminal theme; when false (output
// is being piped, not viewed) it emits plain glyphs without escape codes.
func Terminal(c *qr.Code, color bool) string {
	dark := func(x, y int) bool {
		return x >= 0 && x < c.Size && y >= 0 && y < c.Size && c.Black(x, y)
	}

	var b strings.Builder
	lo, hi := -quietZone, c.Size+quietZone
	for y := lo; y < hi; y += 2 {
		if color {
			b.WriteString(ansiBlackOnWhite)
		}
		for x := lo; x < hi; x++ {
			top, bottom := dark(x, y), dark(x, y+1)
			switch {
			case top && bottom:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case bottom:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		if color {
			b.WriteString(ansiReset)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// SVG renders c as a minimal, self-contained SVG: a white background covering
// the quiet zone plus one black <path> holding every dark module as a unit
// square. The coordinate system is 1 unit per module, so the symbol is
// resolution-independent — it prints crisply at any sticker size. No external
// references, no styles, so it drops straight into a label template.
func SVG(c *qr.Code) []byte {
	n := c.Size + 2*quietZone

	var d strings.Builder
	for y := range c.Size {
		for x := range c.Size {
			if c.Black(x, y) {
				// Offset by the quiet zone; each module is a 1×1 square.
				fmt.Fprintf(&d, "M%d %dh1v1h-1z", x+quietZone, y+quietZone)
			}
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, n, n)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#ffffff"/>`, n, n)
	fmt.Fprintf(&b, `<path fill="#000000" d="%s"/>`, d.String())
	b.WriteString(`</svg>`)
	b.WriteByte('\n')
	return []byte(b.String())
}
