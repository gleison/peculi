package validation

import (
	"fmt"
	"math"
	"testing"
)

func luminance(s string) float64 {
	var r, g, b uint32
	if _, err := fmt.Sscanf(s, "#%02x%02x%02x", &r, &g, &b); err != nil {
		panic(err)
	}
	linear := func(x uint32) float64 {
		v := float64(x) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}
func contrast(a, b string) float64 {
	x, y := luminance(a), luminance(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}
func TestThemeTextContrast(t *testing.T) {
	for _, tt := range []struct{ name, fg, bg string }{
		{"dark main", "#F6F0E5", "#35332F"},
		{"dark secondary", "#D6D0C4", "#4A473F"},
		{"light main", "#35332F", "#F6F0E5"},
		{"light secondary", "#4A473F", "#D6D0C4"},
		{"accent button", "#35332F", "#E6C95F"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ratio := contrast(tt.fg, tt.bg)
			t.Logf("ratio %.2f", ratio)
			if ratio < 4.5 {
				t.Fatalf("contrast %.2f below AA normal text", ratio)
			}
		})
	}
	// Pastel accent on light background must not be used for normal text.
	if contrast("#E6C95F", "#F6F0E5") >= 4.5 {
		t.Fatal("unexpected palette computation")
	}
}
