package qr

import (
	"strings"
	"testing"
)

// darkModules counts the black modules in c's symbol area (excluding the quiet
// zone, which is never black).
func darkModules(c interface {
	Black(x, y int) bool
}, size int) int {
	n := 0
	for y := range size {
		for x := range size {
			if c.Black(x, y) {
				n++
			}
		}
	}
	return n
}

func TestEncode_ProducesSquareSymbol(t *testing.T) {
	cases := []struct {
		name, payload string
	}{
		{"short", "https://wakebox.tech/setup?id=WB-0001&pair=abc"},
		{"realistic", "https://wakebox.tech/setup?id=WB-94e3e0e7&pair=Zx9_K2mQ7pY4nL8sR1tV6wB3cD5fG0hJ"},
		{"localhost", "http://localhost:8080/setup?id=WB-PROV001&pair=tok"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Encode(tc.payload)
			if err != nil {
				t.Fatalf("Encode(%q) error: %v", tc.payload, err)
			}
			// QR versions are 21,25,…,177 modules — always odd and ≥21.
			if c.Size < 21 || c.Size%2 == 0 {
				t.Errorf("Size = %d, want odd value ≥21", c.Size)
			}
		})
	}
}

func TestSVG_StructureAndModuleCount(t *testing.T) {
	c, err := Encode("https://wakebox.tech/setup?id=WB-94e3e0e7&pair=Zx9_K2mQ7pY4n")
	if err != nil {
		t.Fatal(err)
	}
	svg := string(SVG(c))

	if !strings.HasPrefix(svg, "<svg ") {
		t.Errorf("SVG should start with <svg ; got %.20q", svg)
	}
	if !strings.Contains(svg, "</svg>") {
		t.Error("SVG missing closing tag")
	}
	// viewBox must include the quiet zone on every side: size + 2*4.
	wantBox := "viewBox=\"0 0 " + itoa(c.Size+2*quietZone) + " " + itoa(c.Size+2*quietZone) + "\""
	if !strings.Contains(svg, wantBox) {
		t.Errorf("SVG missing %q; got %q", wantBox, svg[:min(80, len(svg))])
	}
	// Exactly one module-square subpath per dark module — proves the SVG is a
	// faithful rendering of the bitmap, not an approximation.
	if got, want := strings.Count(svg, "h1v1h-1z"), darkModules(c, c.Size); got != want {
		t.Errorf("SVG module squares = %d, want %d", got, want)
	}
}

func TestTerminal_ColorPolarityAndDimensions(t *testing.T) {
	c, err := Encode("https://wakebox.tech/setup?id=WB-0001&pair=abc")
	if err != nil {
		t.Fatal(err)
	}

	colored := Terminal(c, true)
	if !strings.Contains(colored, ansiBlackOnWhite) || !strings.Contains(colored, ansiReset) {
		t.Error("colored terminal output should carry black-on-white ANSI codes")
	}

	plain := Terminal(c, false)
	if strings.Contains(plain, "\033[") {
		t.Error("plain terminal output must not contain ANSI escape codes")
	}

	// Two module-rows per text line, including the quiet zone above and below.
	full := c.Size + 2*quietZone
	wantLines := (full + 1) / 2
	if got := strings.Count(plain, "\n"); got != wantLines {
		t.Errorf("plain output lines = %d, want %d", got, wantLines)
	}
	// Each rendered line spans the full width (symbol + both quiet zones).
	for i, line := range strings.Split(strings.TrimRight(plain, "\n"), "\n") {
		if got := len([]rune(line)); got != full {
			t.Errorf("line %d width = %d runes, want %d", i, got, full)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
