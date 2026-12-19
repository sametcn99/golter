package converter

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"

	webpdecode "golang.org/x/image/webp"

	"github.com/chai2010/webp"
)

// ImageConverter handles image format conversions with optimization
type ImageConverter struct{}

func (c *ImageConverter) Name() string {
	return "Image Converter"
}

func (c *ImageConverter) SupportedSourceExtensions() []string        { return sources(Image) }
func (c *ImageConverter) SupportedTargetFormats(src string) []string { return targets(Image, src) }
func (c *ImageConverter) CanConvert(src, dst string) bool            { return supports(Image, src, dst) }
func (c *ImageConverter) Convert(ctx context.Context, src, target string, opts Options) error {
	return ConvertNew(ctx, c, src, target, opts)
}

func (c *ImageConverter) encode(ctx context.Context, src, target string, opts Options) (err error) {
	// Open source file
	file, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	// Decode image
	var img image.Image
	var format string
	var prefix bytes.Buffer
	reader := contextReader{ctx, file}
	cfg, format, err := image.DecodeConfig(io.TeeReader(io.LimitReader(reader, 8<<20), &prefix))
	if err != nil {
		return fmt.Errorf("image header: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 64_000_000/cfg.Height {
		return errors.New("image exceeds 64 megapixel limit")
	}
	meta, err := inspectImage(ctx, file, format)
	if err != nil {
		return fmt.Errorf("image metadata: %w", err)
	}
	input := bufio.NewReader(io.MultiReader(&prefix, reader))
	header, _ := input.Peek(12)
	if len(header) == 12 && string(header[:4]) == "RIFF" && string(header[8:]) == "WEBP" {
		format = "webp"
		if meta.losslessOffset > 12 {
			native, e := webpdecode.DecodeConfig(meta.losslessReader(file))
			if e != nil || native.Width != cfg.Width || native.Height != cfg.Height {
				return errors.New("invalid WebP canvas size")
			}
			img, err = webpdecode.Decode(contextReader{ctx, meta.losslessReader(file)})
		} else {
			img, err = webpdecode.Decode(input)
		}
	} else {
		img, format, err = image.Decode(input)
	}
	if err != nil {
		return fmt.Errorf("failed to decode image (format: %s): %w", format, err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if meta.orientation > 1 {
		img = orientedImage{img, meta.orientation}
	}
	// Parse quality option
	quality := parseQuality(opts)

	// Create output file
	outFile, err := os.Create(target)
	if err != nil {
		return fmt.Errorf("failed to create output file: %w", err)
	}
	defer func() { err = errors.Join(err, outFile.Close()) }()

	// Encode to target format with optimized settings
	targetLower := strings.ToLower(target)
	var w io.Writer = outFile
	if !strings.HasSuffix(targetLower, ".webp") {
		w, err = meta.writer(outFile, filepath.Ext(targetLower))
		if err != nil {
			return err
		}
	}

	switch {
	case strings.HasSuffix(targetLower, ".png"):
		encoder := png.Encoder{
			CompressionLevel: pngLevel(opts),
		}
		if err := encoder.Encode(w, img); err != nil {
			return fmt.Errorf("failed to encode PNG: %w", err)
		}
		return nil

	case strings.HasSuffix(targetLower, ".jpg"), strings.HasSuffix(targetLower, ".jpeg"):
		if err := jpeg.Encode(w, img, &jpeg.Options{Quality: quality}); err != nil {
			return fmt.Errorf("failed to encode JPEG: %w", err)
		}
		return nil

	case strings.HasSuffix(targetLower, ".webp"):
		// libwebp takes straight RGBA bytes through its image.RGBA API.
		straight, ok := img.(*image.NRGBA)
		if !ok {
			straight = image.NewNRGBA(img.Bounds())
			draw.Draw(straight, straight.Bounds(), img, img.Bounds().Min, draw.Src)
		}
		pixels := &image.RGBA{Pix: straight.Pix, Stride: straight.Stride, Rect: straight.Rect}
		var encoded bytes.Buffer
		if meta.profile != nil {
			w = &encoded
		}
		if err := webp.Encode(w, pixels, &webp.Options{
			Quality:  float32(quality),
			Lossless: quality >= 92,
			Exact:    quality >= 92,
		}); err != nil {
			return fmt.Errorf("failed to encode WebP: %w", err)
		}
		if meta.profile != nil {
			data, e := webp.SetMetadata(encoded.Bytes(), meta.profile, "ICCP")
			if e != nil {
				return e
			}
			_, e = outFile.Write(data)
			return e
		}
		return nil

	default:
		return fmt.Errorf("unsupported target format: %s", target)
	}
}

// parseQuality extracts and normalizes quality from options
func parseQuality(opts Options) int {
	switch opts.profile() {
	case High, Lossless:
		return 92
	case Balanced:
		return 75
	case Compact:
		return 55
	default:
		return 80
	}
}

func pngLevel(o Options) png.CompressionLevel {
	if o.profile() == Fast {
		return png.BestSpeed
	}
	if o.profile() == Maximum {
		return png.BestCompression
	}
	return getPNGCompressionLevel(parseQuality(o))
}

// getPNGCompressionLevel returns the appropriate PNG compression level
func getPNGCompressionLevel(quality int) png.CompressionLevel {
	switch {
	case quality >= 70:
		return png.DefaultCompression
	default:
		return png.BestCompression
	}
}
