package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"math"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	maxImageDimension = 12000
	maxImagePixels    = 40_000_000
	jpegQuality       = 82
)

// ErrImageTooLarge is returned when an image's decoded pixel dimensions exceed safety limits.
var ErrImageTooLarge = errors.New("image dimensions exceed maximum allowed limits")

// VariantSpec describes a responsive thumbnail size target.
type VariantSpec struct {
	Name     string
	MaxWidth int
}

// DefaultVariantSpecs defines responsive image breakpoints generated for uploaded raster images.
var DefaultVariantSpecs = []VariantSpec{
	{Name: "sm", MaxWidth: 400},
	{Name: "md", MaxWidth: 800},
	{Name: "lg", MaxWidth: 1600},
}

// GeneratedVariant holds an encoded thumbnail ready to be stored.
type GeneratedVariant struct {
	KeyName   string
	Ext       string
	MimeType  string
	Width     int
	Height    int
	Data      []byte
	SizeBytes int64
}

// IsRasterImageMIME reports whether mimeType is a supported decodable raster image.
func IsRasterImageMIME(mimeType string) bool {
	switch mimeType {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

// DecodeAndGenerateVariants decodes a raster image (with decompression-bomb dimension checks)
// and generates pure-Go WebP and JPEG responsive thumbnails.
func DecodeAndGenerateVariants(data []byte) (int, int, []GeneratedVariant, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, nil, fmt.Errorf("decoding image config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageDimension || cfg.Height > maxImageDimension || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return 0, 0, nil, ErrImageTooLarge
	}

	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return 0, 0, nil, fmt.Errorf("decoding image: %w", err)
	}

	bounds := src.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()

	var variants []GeneratedVariant
	for _, spec := range DefaultVariantSpecs {
		if srcW <= spec.MaxWidth {
			continue
		}
		targetW := spec.MaxWidth
		targetH := int(math.Round(float64(srcH) * float64(targetW) / float64(srcW)))
		if targetH < 1 {
			targetH = 1
		}

		dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)

		// Encode pure-Go WebP variant.
		var webpBuf bytes.Buffer
		if err := nativewebp.Encode(&webpBuf, dst, nil); err == nil && webpBuf.Len() > 0 {
			webpBytes := webpBuf.Bytes()
			variants = append(variants, GeneratedVariant{
				KeyName:   spec.Name + "_webp",
				Ext:       ".webp",
				MimeType:  "image/webp",
				Width:     targetW,
				Height:    targetH,
				Data:      webpBytes,
				SizeBytes: int64(len(webpBytes)),
			})
		}

		// Encode pure-Go JPEG variant.
		var jpgBuf bytes.Buffer
		if err := jpeg.Encode(&jpgBuf, dst, &jpeg.Options{Quality: jpegQuality}); err == nil && jpgBuf.Len() > 0 {
			jpgBytes := jpgBuf.Bytes()
			variants = append(variants, GeneratedVariant{
				KeyName:   spec.Name + "_jpeg",
				Ext:       ".jpg",
				MimeType:  "image/jpeg",
				Width:     targetW,
				Height:    targetH,
				Data:      jpgBytes,
				SizeBytes: int64(len(jpgBytes)),
			})
		}
	}

	return srcW, srcH, variants, nil
}
