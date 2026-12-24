// Package media validates uploads, produces responsive image variants and
// stores them. See docs/DESIGN.md §7 (uploads) and §9 (variants).
//
// Variants are JPEG only for now: AVIF and WebP need an encoder the pure-Go,
// CGO-free build does not have.
package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png" // decoder
	"io"
	"sync"

	_ "golang.org/x/image/tiff" // decoder
	_ "golang.org/x/image/webp" // decoder
)

var (
	ErrTooLarge    = errors.New("file too large")
	ErrUnsupported = errors.New("unsupported image type")
)

// MaxUploadBytes is the admin upload cap.
const MaxUploadBytes = 40 << 20

// The server has 256 MB of memory, so decoded size is bounded too. Measured
// peaks: about 160 MB for a 48 MP ordinary JPEG, 450 MB for a progressive one.
const (
	MaxPixels       = 50_000_000 // ordinary (baseline) JPEG
	MaxPixelsCostly = 16_000_000 // progressive JPEG, PNG, TIFF, WebP
)

// pixelCap is the largest image of this kind the server will decode.
func pixelCap(mime string, data []byte) int64 {
	if mime != "image/jpeg" {
		return MaxPixelsCostly
	}
	for i := 2; i+4 <= len(data) && data[i] == 0xFF; {
		marker, size := data[i+1], int(binary.BigEndian.Uint16(data[i+2:]))
		switch {
		case marker == 0xC0 || marker == 0xC1:
			return MaxPixels
		case marker == 0xDA || size < 2:
			return MaxPixelsCostly
		}
		i += 2 + size
	}
	return MaxPixelsCostly
}

// Widths are the responsive variant widths, ascending.
var Widths = []int{320, 640, 960, 1280, 1920, 2560}

// GatedWidth and above are only served to signed-in users (DESIGN §9).
const GatedWidth = 2560

// Sniff identifies an image by magic bytes. Extensions and client MIME types
// are ignored.
func Sniff(head []byte) (string, error) {
	has := func(at int, magic string) bool {
		return len(head) >= at+len(magic) && string(head[at:at+len(magic)]) == magic
	}
	switch {
	case has(0, "\xff\xd8\xff"):
		return "image/jpeg", nil
	case has(0, "\x89PNG\r\n\x1a\n"):
		return "image/png", nil
	case has(0, "II*\x00"), has(0, "MM\x00*"):
		return "image/tiff", nil
	case has(0, "RIFF") && has(8, "WEBP"):
		return "image/webp", nil
	}
	return "", ErrUnsupported
}

// VariantWidths returns the standard widths not larger than the original
// (never upscale); an original smaller than all of them keeps its own width.
func VariantWidths(originalWidth int) []int {
	var out []int
	for _, w := range Widths {
		if w <= originalWidth {
			out = append(out, w)
		}
	}
	if len(out) == 0 && originalWidth > 0 {
		out = []int{originalWidth}
	}
	return out
}

// Key is the content-addressed storage key.
func Key(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:20]
}

// Variant is one generated file.
type Variant struct {
	Width, Height int
	Format        string // "jpeg"
	Data          []byte
}

// Result of processing an upload. Width and Height are the upright original's.
type Result struct {
	Key           string
	Width, Height int
	LQIP          string // data:image/jpeg;base64,… ≤ 1 KB
	Variants      []Variant
}

// decoding serialises uploads, to bound memory.
var decoding sync.Mutex

// Process reads at most MaxUploadBytes, sniffs, decodes, and re-encodes every
// variant (which strips EXIF/GPS metadata).
func Process(r io.Reader) (Result, error) {
	// One upload at a time holds its bytes and pixels in memory.
	decoding.Lock()
	defer decoding.Unlock()
	data, err := io.ReadAll(io.LimitReader(r, MaxUploadBytes+1))
	if err != nil {
		return Result{}, fmt.Errorf("read upload: %w", err)
	}
	if len(data) > MaxUploadBytes {
		return Result{}, ErrTooLarge
	}
	mime, err := Sniff(data)
	if err != nil {
		return Result{}, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return Result{}, ErrUnsupported
	}
	if int64(cfg.Width)*int64(cfg.Height) > pixelCap(mime, data) {
		return Result{}, ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Result{}, ErrUnsupported
	}

	turn := 1
	if mime == "image/jpeg" {
		turn = exifOrientation(data)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if turn >= 5 { // 5–8 swap the axes
		w, h = h, w
	}
	res := Result{Key: Key(data), Width: w, Height: h}

	widths := VariantWidths(w)
	// Scale once from the original to the largest variant, turn that upright,
	// then derive the smaller ones from it.
	top := widths[len(widths)-1]
	tw, th := top, max(1, top*h/w)
	if turn >= 5 {
		tw, th = th, tw
	}
	big := orient(scale(src, tw, th), turn)
	for _, vw := range widths {
		img := big
		if vw != top {
			img = scale(big, vw, max(1, vw*h/w))
		}
		out, err := encode(img, 85)
		if err != nil {
			return Result{}, err
		}
		res.Variants = append(res.Variants, Variant{Width: vw, Height: img.Bounds().Dy(), Format: "jpeg", Data: out})
	}
	tiny, err := encode(scale(big, 16, max(1, 16*h/w)), 40)
	if err != nil {
		return Result{}, err
	}
	res.LQIP = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(tiny)
	return res, nil
}

func encode(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), nil
}

// scale downsizes by averaging the source pixels under each output pixel. It
// converts one band of source rows at a time, so a 50 MP original never needs
// a second full-size buffer. Transparency is flattened onto white.
func scale(src image.Image, dw, dh int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	band := image.NewRGBA(image.Rect(0, 0, sw, sh/dh+2))
	for y := 0; y < dh; y++ {
		y0 := y * sh / dh
		y1 := max(y0+1, (y+1)*sh/dh)
		r := image.Rect(0, 0, sw, y1-y0)
		draw.Draw(band, r, image.White, image.Point{}, draw.Src)
		draw.Draw(band, r, src, image.Pt(b.Min.X, b.Min.Y+y0), draw.Over)
		for x := 0; x < dw; x++ {
			x0 := x * sw / dw
			x1 := max(x0+1, (x+1)*sw/dw)
			var sum [3]uint64
			for sy := 0; sy < y1-y0; sy++ {
				row := band.Pix[sy*band.Stride+x0*4 : sy*band.Stride+x1*4]
				for i := 0; i < len(row); i += 4 {
					sum[0] += uint64(row[i])
					sum[1] += uint64(row[i+1])
					sum[2] += uint64(row[i+2])
				}
			}
			n := uint64(x1-x0) * uint64(y1-y0) //nolint:gosec // G115: both are at least 1
			p := dst.Pix[y*dst.Stride+x*4:]
			for c := range sum {
				p[c] = uint8((sum[c] + n/2) / n) //nolint:gosec // G115: an average of bytes is a byte
			}
			p[3] = 255
		}
	}
	return dst
}

// orient applies the EXIF orientation (1–8) to the pixels.
func orient(src *image.RGBA, o int) *image.RGBA {
	if o <= 1 || o > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(x, y))
		}
	}
	return dst
}

// exifOrientation returns the Orientation tag of a JPEG, or 1.
func exifOrientation(j []byte) int {
	for i := 2; i+4 <= len(j) && j[i] == 0xFF; {
		marker, size := j[i+1], int(binary.BigEndian.Uint16(j[i+2:]))
		if marker == 0xDA || size < 2 || i+2+size > len(j) {
			break
		}
		seg := j[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	var bo binary.ByteOrder = binary.BigEndian
	if string(t[:2]) == "II" {
		bo = binary.LittleEndian
	}
	off := int(bo.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	for n, p := int(bo.Uint16(t[off:])), off+2; n > 0 && p+12 <= len(t); n, p = n-1, p+12 {
		if bo.Uint16(t[p:]) == 0x0112 {
			if v := int(bo.Uint16(t[p+8:])); v >= 1 && v <= 8 {
				return v
			}
		}
	}
	return 1
}
