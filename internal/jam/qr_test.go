package jam

import (
	"strings"
	"testing"
)

func TestSVG(t *testing.T) {
	svg, err := SVG("https://open.spotify.com/socialsession/AbC123")
	if err != nil {
		t.Fatal(err)
	}
	s := string(svg)
	if !strings.HasPrefix(s, "<svg") || !strings.HasSuffix(s, "</svg>") || !strings.Contains(s, "M2 2h7") {
		t.Fatalf("unexpected svg (finder pattern missing?): %.200s", s)
	}
	if len(svg) > 12000 {
		t.Fatalf("svg too big for the TV: %d bytes", len(svg))
	}
}
