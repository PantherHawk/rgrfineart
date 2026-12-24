package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// orientation builds a minimal Exif APP1 segment carrying only Orientation.
func orientation(j []byte, o byte) []byte {
	p := []byte("Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00")
	p = append(p, o, 0, 0, 0, 0, 0, 0)
	out := append([]byte{}, j[:2]...)
	out = append(out, 0xFF, 0xE1, 0, byte(len(p)+2))
	out = append(out, p...)
	return append(out, j[2:]...)
}

// A phone photo stored sideways must come out upright once EXIF is stripped.
func TestProcessAppliesOrientation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			c := color.RGBA{0, 0, 255, 255}
			if x < 400 {
				c = color.RGBA{255, 0, 0, 255} // left half red → top after a 90° clockwise turn
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	res, err := Process(bytes.NewReader(orientation(buf.Bytes(), 6)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Width != 400 || res.Height != 800 {
		t.Fatalf("got %dx%d, want 400x800", res.Width, res.Height)
	}
	out, err := jpeg.Decode(bytes.NewReader(res.Variants[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	b := out.Bounds()
	if r, _, bl, _ := out.At(b.Dx()/2, b.Dy()/8).RGBA(); r < bl {
		t.Error("top should be red")
	}
	if r, _, bl, _ := out.At(b.Dx()/2, b.Dy()*7/8).RGBA(); bl < r {
		t.Error("bottom should be blue")
	}
}

func TestProcessFlattensTransparencyOntoWhite(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 400, 400))); err != nil {
		t.Fatal(err)
	}
	res, err := Process(&buf)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := jpeg.Decode(bytes.NewReader(res.Variants[0].Data))
	if r, _, _, _ := out.At(10, 10).RGBA(); r < 0xf000 {
		t.Errorf("transparent pixels should be white, got %x", r)
	}
}

// A small file can declare a huge image; refuse before allocating it.
func TestProcessRejectsTooManyPixels(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 10000, 6000))); err != nil {
		t.Fatal(err)
	}
	if _, err := Process(&buf); !errors.Is(err, ErrTooLarge) {
		t.Errorf("60 MP: %v", err)
	}
}

func TestLocalStoreKeepsGatedFilesOutOfThePublicDir(t *testing.T) {
	dir := t.TempDir()
	s := NewLocal(dir)
	ctx := context.Background()
	if err := s.Put(ctx, "abc/320.jpg", []byte("a"), false); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "abc/2560.jpg", []byte("b"), true); err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	get := func(p string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		return w.Code
	}
	if get("/abc/320.jpg") != 200 {
		t.Error("public variant should be served")
	}
	for _, p := range []string{"/abc/2560.jpg", "/abc/", "/", "/../private/abc/2560.jpg", "/%2e%2e/private/abc/2560.jpg"} {
		if c := get(p); c == 200 {
			t.Errorf("GET %s must not succeed", p)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "private", "abc", "2560.jpg")); err != nil {
		t.Error(err)
	}
	for _, k := range []string{"../x", "/etc/x", "a/../../x"} {
		if err := s.Put(ctx, k, []byte("x"), false); err == nil {
			t.Errorf("key %q accepted", k)
		}
	}
}

// The signer must reproduce the worked GET Object example in AWS's SigV4 docs.
func TestSigV4MatchesAWSExample(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	req.Header.Set("Range", "bytes=0-9")
	sign(req, nil, "AKIAIOSFODNN7EXAMPLE", "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "us-east-1",
		time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	want := "Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"
	if got := req.Header.Get("Authorization"); !strings.HasSuffix(got, want) {
		t.Errorf("authorization = %s", got)
	}
}

func TestR2UsesTheRightBucket(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+r.Header.Get("Content-Type")+" "+string(b))
		if strings.Contains(r.URL.Path, "fail") {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	s := &R2{Endpoint: srv.URL, AccessKey: "k", SecretKey: "s", Public: "pub", Private: "priv"}
	ctx := context.Background()
	if err := s.Put(ctx, "abc/320.jpg", []byte("a"), false); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "abc/2560.jpg", []byte("b"), true); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "fail.jpg", nil, false); err == nil {
		t.Error("a non-2xx answer must be an error")
	}
	want := []string{"PUT /pub/abc/320.jpg image/jpeg a", "PUT /priv/abc/2560.jpg image/jpeg b"}
	if len(got) < 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("requests %q", got)
	}
}

// Only ordinary JPEGs decode cheaply enough to allow 50 MP on a 256 MB machine.
func TestMemoryHungryFormatsHaveALowerPixelCap(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 5000, 4000))); err != nil {
		t.Fatal(err)
	}
	if _, err := Process(&buf); !errors.Is(err, ErrTooLarge) {
		t.Errorf("20 MP PNG: %v", err)
	}
	baseline := []byte{0xFF, 0xD8, 0xFF, 0xC0, 0, 2, 0xFF, 0xDA, 0, 2}
	progressive := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 4, 0, 0, 0xFF, 0xC2, 0, 2, 0xFF, 0xDA, 0, 2}
	if pixelCap("image/jpeg", baseline) != MaxPixels || pixelCap("image/jpeg", progressive) != MaxPixelsCostly {
		t.Error("progressive JPEG detection")
	}
}
