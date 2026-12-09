// Package media validates uploads and produces responsive image variants.
// See docs/DESIGN.md §7 (uploads) and §9 (variants). M1: stubs.
//
// M6 decides the encoder: pure-Go JPEG via image/jpeg is the floor; AVIF/WebP
// via libvips (govips) in the Docker image is the target.
package media

import (
	"errors"
	"io"
)

var (
	ErrNotImplemented = errors.New("not implemented")
	ErrTooLarge       = errors.New("file too large")
	ErrUnsupported    = errors.New("unsupported image type")
)

// MaxUploadBytes is the admin upload cap.
const MaxUploadBytes = 40 << 20

// Widths are the responsive variant widths, ascending.
var Widths = []int{320, 640, 960, 1280, 1920, 2560}

// GatedWidth and above are only served to signed-in users (DESIGN §9).
const GatedWidth = 2560

// Sniff identifies an image by magic bytes: "image/jpeg", "image/png",
// "image/tiff", "image/webp". Extensions and client MIME types are ignored.
func Sniff(head []byte) (mime string, err error) { return "", ErrNotImplemented }

// VariantWidths returns the subset of Widths not larger than the original
// (never upscale), always including at least the original width if it is
// smaller than the smallest standard width.
func VariantWidths(originalWidth int) []int { return nil }

// Key is the content-addressed storage key: hex(sha256(data))[:20].
func Key(data []byte) string { return "" }

// Variant is one generated file.
type Variant struct {
	Width, Height int
	Format        string // "jpeg" (M6 adds "webp", "avif")
	Data          []byte
}

// Result of processing an upload.
type Result struct {
	Key           string
	Width, Height int
	LQIP          string // data:image/jpeg;base64,… ≤ 1 KB
	Variants      []Variant
}

// Process reads at most MaxUploadBytes, sniffs, decodes, and re-encodes every
// variant (which strips EXIF/GPS metadata).
func Process(r io.Reader) (Result, error) { return Result{}, ErrNotImplemented }
