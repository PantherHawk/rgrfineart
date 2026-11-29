package media

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"reflect"
	"strings"
	"testing"
)

func makeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, x%h, color.RGBA{200, 50, 50, 255})
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withEXIF splices a fake APP1 Exif segment containing GPS text after SOI.
func withEXIF(j []byte) []byte {
	payload := append([]byte("Exif\x00\x00"), []byte("GPS 40.7128N 74.0060W SECRET")...)
	seg := []byte{0xFF, 0xE1, byte((len(payload) + 2) >> 8), byte((len(payload) + 2) & 0xff)}
	seg = append(seg, payload...)
	out := append([]byte{}, j[:2]...)
	out = append(out, seg...)
	return append(out, j[2:]...)
}

func TestSniff(t *testing.T) {
	var p bytes.Buffer
	_ = png.Encode(&p, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	cases := []struct {
		head []byte
		want string
	}{
		{makeJPEG(t, 4, 4), "image/jpeg"},
		{p.Bytes(), "image/png"},
		{[]byte("II*\x00rest"), "image/tiff"},
		{[]byte("MM\x00*rest"), "image/tiff"},
		{[]byte("RIFF\x00\x00\x00\x00WEBPVP8 "), "image/webp"},
	}
	for _, c := range cases {
		got, err := Sniff(c.head)
		if err != nil || got != c.want {
			t.Errorf("Sniff → %q,%v want %q", got, err, c.want)
		}
	}
	for _, bad := range [][]byte{[]byte("<svg xmlns="), []byte("%PDF-1.7"), []byte("GIF89a"), {}} {
		if _, err := Sniff(bad); !errors.Is(err, ErrUnsupported) {
			t.Errorf("Sniff(%q) should be unsupported, got %v", bad, err)
		}
	}
}

func TestVariantWidths(t *testing.T) {
	cases := map[int][]int{
		4000: {320, 640, 960, 1280, 1920, 2560},
		1300: {320, 640, 960, 1280},
		1280: {320, 640, 960, 1280},
		200:  {200},
	}
	for in, want := range cases {
		if got := VariantWidths(in); !reflect.DeepEqual(got, want) {
			t.Errorf("VariantWidths(%d) = %v want %v", in, got, want)
		}
	}
}

func TestKey(t *testing.T) {
	a, b := Key([]byte("one")), Key([]byte("two"))
	if len(a) != 20 || a == b || a != Key([]byte("one")) {
		t.Errorf("keys: %q %q", a, b)
	}
}

func TestProcessStripsEXIFAndMakesVariants(t *testing.T) {
	src := withEXIF(makeJPEG(t, 1400, 1000))
	if !bytes.Contains(src, []byte("SECRET")) {
		t.Fatal("fixture should contain EXIF")
	}
	res, err := Process(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 1400 || res.Height != 1000 || res.Key == "" {
		t.Errorf("dims/key: %+v", res)
	}
	if !strings.HasPrefix(res.LQIP, "data:image/jpeg;base64,") || len(res.LQIP) > 1400 {
		t.Errorf("LQIP missing or too big (%d)", len(res.LQIP))
	}
	widths := []int{}
	for _, v := range res.Variants {
		if bytes.Contains(v.Data, []byte("SECRET")) || bytes.Contains(v.Data, []byte("Exif")) {
			t.Errorf("variant %d still has EXIF", v.Width)
		}
		if v.Format == "jpeg" {
			widths = append(widths, v.Width)
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(v.Data))
			if err != nil || cfg.Width != v.Width {
				t.Errorf("variant %d not a valid jpeg of that width: %v", v.Width, err)
			}
			wantH := v.Width * 1000 / 1400
			if d := cfg.Height - wantH; d < -1 || d > 1 {
				t.Errorf("aspect ratio drift at %d: h=%d want≈%d", v.Width, cfg.Height, wantH)
			}
		}
	}
	if !reflect.DeepEqual(widths, []int{320, 640, 960, 1280}) {
		t.Errorf("jpeg widths %v", widths)
	}
}

func TestProcessRejects(t *testing.T) {
	if _, err := Process(strings.NewReader("<svg onload=alert(1)>")); !errors.Is(err, ErrUnsupported) {
		t.Errorf("svg: %v", err)
	}
	big := io.MultiReader(bytes.NewReader(makeJPEG(t, 8, 8)), bytes.NewReader(make([]byte, MaxUploadBytes)))
	if _, err := Process(big); !errors.Is(err, ErrTooLarge) {
		t.Errorf("oversize: %v", err)
	}
}
