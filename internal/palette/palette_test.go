package palette

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func lum(c [3]float64) float64 { return .299*c[0] + .587*c[1] + .114*c[2] }

func TestWhiteCoverStaysDark(t *testing.T) {
	for _, gray := range [][3]float64{{1, 1, 1}, {.9, .9, .88}, {.6, .6, .6}} {
		if l := lum(Tone(gray)); l > .25 {
			t.Fatalf("gray cover %v gave luminance %.2f (too light over the whole bar)", gray, l)
		}
	}
}

func TestColorfulCoverKeepsItsColor(t *testing.T) {
	c := Tone([3]float64{.9, .2, .3})
	if c[0] < .3 || c[0] <= c[1]*2 {
		t.Fatalf("a red cover lost its color: %v", c)
	}
	if mx := max(c[0], c[1], c[2]); mx > .381 {
		t.Fatalf("color too bright: %v", c)
	}
}

func TestBlackCoverIsNotInvisible(t *testing.T) {
	c := Tone([3]float64{0, 0, 0})
	if c[0] < 0 || c[1] < 0 || c[2] < 0 {
		t.Fatalf("negative channel: %v", c)
	}
}

func TestFromImageReadsThirds(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 30, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 30; x++ {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 10 {
				c = color.RGBA{0, 255, 0, 255}
			}
			if x >= 20 {
				c = color.RGBA{0, 0, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	got := FromImage(img)
	if !(got[0][0] > got[0][1] && got[1][1] > got[1][0] && got[2][2] > got[2][0]) {
		t.Fatalf("thirds not separated: %v", got)
	}
	for _, c := range got {
		if lum(c) > .39 {
			t.Fatalf("too bright: %v", c)
		}
	}
}

func TestFromURL(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var buf bytes.Buffer
	png.Encode(&buf, img)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(buf.Bytes()) }))
	defer srv.Close()
	old := Client
	Client = srv.Client()
	defer func() { Client = old }()
	if _, err := FromURL(context.Background(), srv.URL+"/c.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := FromURL(context.Background(), "http://insecure/c.png"); err == nil {
		t.Fatal("http cover accepted")
	}
}
