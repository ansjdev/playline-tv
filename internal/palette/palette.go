// Package palette takes 3 dark, saturated colors from an album cover for the TV background. It
// runs on the server so the TV only receives three numbers.
package palette

import (
	"context"
	"errors"
	"image"
	_ "image/jpeg" // Spotify covers
	_ "image/png"
	"io"
	"math"
	"net/http"
	"net/url"
	"time"
)

// Default colors when there is no cover: dark green, blue and purple.
var Default = [][3]float64{{.06, .38, .2}, {.08, .18, .38}, {.28, .1, .32}}

// Client fetches covers.
var Client = &http.Client{Timeout: 10 * time.Second}

// FromURL downloads a cover and returns its 3 colors (left, middle, right thirds).
func FromURL(ctx context.Context, u string) ([][3]float64, error) {
	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme != "https" {
		return nil, errors.New("capa com endereço inválido")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("capa: HTTP " + resp.Status)
	}
	img, _, err := image.Decode(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return FromImage(img), nil
}

// FromImage averages the image's left, middle and right thirds and tones each color down.
func FromImage(img image.Image) [][3]float64 {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return Default
	}
	out := make([][3]float64, 3)
	step := max(1, min(w, h)/48) // sample a grid, not every pixel
	for third := 0; third < 3; third++ {
		x0, x1 := b.Min.X+w*third/3, b.Min.X+w*(third+1)/3
		var r, g, bl, n float64
		for y := b.Min.Y; y < b.Max.Y; y += step {
			for x := x0; x < x1; x += step {
				cr, cg, cb, _ := img.At(x, y).RGBA()
				r += float64(cr) / 65535
				g += float64(cg) / 65535
				bl += float64(cb) / 65535
				n++
			}
		}
		if n == 0 {
			return Default
		}
		out[third] = Tone([3]float64{r / n, g / n, bl / n})
	}
	return out
}

// Tone boosts saturation and keeps brightness between 0.16 and a ceiling, so the background is
// never light and the text stays readable. Colorful covers may reach 0.38; grays (a white or a
// black-and-white cover) stop at 0.24, since a light gray over the whole bar reads as light.
func Tone(c [3]float64) [3]float64 {
	m := (c[0] + c[1] + c[2]) / 3
	var s [3]float64
	mx, mn := 0.001, math.Inf(1)
	for i, v := range c {
		s[i] = m + (v-m)*1.6
		mx = math.Max(mx, s[i])
		mn = math.Min(mn, s[i])
	}
	chroma := math.Max(0, mx-math.Max(0, mn)) / mx // 0 = gray, 1 = pure color
	ceiling := .24 + .14*math.Min(1, chroma/.5)
	want := math.Min(ceiling, math.Max(.16, mx*.5))
	for i := range s {
		s[i] = math.Round(math.Max(0, s[i]/mx*want)*1000) / 1000
	}
	return s
}
