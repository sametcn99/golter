package converter

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/chai2010/webp"
)

func createTestImage(t *testing.T, path string) {
	width := 10
	height := 10
	upLeft := image.Point{0, 0}
	lowRight := image.Point{width, height}
	img := image.NewNRGBA(image.Rectangle{upLeft, lowRight})

	// Set color for each pixel
	for x := 0; x < width; x++ {
		for y := 0; y < height; y++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(20 * x), G: uint8(20 * y), B: 50, A: uint8(100 + 12*x)})
		}
	}

	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("failed to create test image: %v", err)
	}
	defer f.Close()

	ext := filepath.Ext(path)
	switch ext {
	case ".png":
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("failed to encode png: %v", err)
		}
	case ".jpg", ".jpeg":
		if err := jpeg.Encode(f, img, nil); err != nil {
			t.Fatalf("failed to encode jpeg: %v", err)
		}
	case ".webp":
		if err := webp.Encode(f, img, nil); err != nil {
			t.Fatalf("failed to encode webp: %v", err)
		}
	default:
		t.Fatalf("unsupported test image format: %s", ext)
	}
}

func TestImageConverter_Convert_Integration_Exhaustive(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "golter_img_test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	c := &ImageConverter{}
	formats := []string{".jpg", ".jpeg", ".png", ".webp"}
	qualities := []string{"High", "Balanced", "Low"}

	for _, srcExt := range formats {
		srcName := "test" + srcExt
		srcPath := filepath.Join(tmpDir, srcName)
		createTestImage(t, srcPath)

		for _, targetExt := range formats {
			for _, quality := range qualities {
				testName := fmt.Sprintf("%s->%s (%s)", srcExt, targetExt, quality)
				t.Run(testName, func(t *testing.T) {
					targetName := fmt.Sprintf("out_%s_%s%s", srcExt[1:], quality, targetExt)
					targetPath := filepath.Join(tmpDir, targetName)

					opts := Options{Quality: quality}
					err := c.Convert(context.Background(), srcPath, targetPath, opts)
					if err != nil {
						t.Errorf("Convert failed: %v", err)
						return
					}

					decoded := decodeImage(t, targetPath)
					if decoded.Bounds() != image.Rect(0, 0, 10, 10) {
						t.Fatal(decoded.Bounds())
					}
					if srcExt == ".png" && (targetExt == ".png" || (targetExt == ".webp" && quality == "High")) {
						original := decodeImage(t, srcPath)
						for y := 0; y < 10; y++ {
							for x := 0; x < 10; x++ {
								if color.NRGBAModel.Convert(original.At(x, y)) != color.NRGBAModel.Convert(decoded.At(x, y)) {
									t.Fatalf("pixel (%d,%d) changed: %v -> %v", x, y, original.At(x, y), decoded.At(x, y))
								}
							}
						}
					}

				})
			}
		}
	}
}

func TestImageConverter_Name(t *testing.T) {
	c := &ImageConverter{}
	if c.Name() != "Image Converter" {
		t.Errorf("Name() = %v, want %v", c.Name(), "Image Converter")
	}
}

func TestImageConverter_CanConvert(t *testing.T) {
	c := &ImageConverter{}
	tests := []struct {
		src    string
		target string
		want   bool
	}{
		{".jpg", ".png", true},
		{".jpeg", ".webp", true},
		{".png", ".jpg", true},
		{".webp", ".jpeg", true},
		{".txt", ".png", false},
		{".jpg", ".txt", false},
		{".JPG", ".PNG", true}, // Case insensitive
	}

	for _, tt := range tests {
		if got := c.CanConvert(tt.src, tt.target); got != tt.want {
			t.Errorf("CanConvert(%q, %q) = %v, want %v", tt.src, tt.target, got, tt.want)
		}
	}
}

func TestImageConverter_SupportedSourceExtensions(t *testing.T) {
	c := &ImageConverter{}
	got := c.SupportedSourceExtensions()
	want := []string{".jpg", ".jpeg", ".png", ".webp"}

	if len(got) != len(want) {
		t.Errorf("SupportedSourceExtensions() length = %v, want %v", len(got), len(want))
	}

	// Check content
	m := make(map[string]bool)
	for _, v := range got {
		m[v] = true
	}
	for _, v := range want {
		if !m[v] {
			t.Errorf("SupportedSourceExtensions() missing %v", v)
		}
	}
}

func TestImageConverter_SupportedTargetFormats(t *testing.T) {
	c := &ImageConverter{}

	// Supported source
	got := c.SupportedTargetFormats(".jpg")
	want := []string{".jpg", ".png", ".webp"}
	if len(got) != len(want) {
		t.Errorf("SupportedTargetFormats(.jpg) length = %v, want %v", len(got), len(want))
	}

	// Unsupported source
	got = c.SupportedTargetFormats(".txt")
	if got != nil {
		t.Errorf("SupportedTargetFormats(.txt) = %v, want nil", got)
	}
}

func TestParseQuality(t *testing.T) {
	tests := []struct {
		name string
		opts Options
		want int
	}{
		{"Default", Options{}, 80},
		{"High", Options{Quality: "High"}, 92},
		{"Balanced", Options{Quality: "Balanced"}, 75},
		{"Medium", Options{Quality: "Medium"}, 75},
		{"Compact", Options{Quality: "Compact"}, 55},
		{"Low", Options{Quality: "Low"}, 55},
		{"Unknown", Options{Quality: "Super"}, 80},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseQuality(tt.opts); got != tt.want {
				t.Errorf("parseQuality() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestGetPNGCompressionLevel(t *testing.T) {
	tests := []struct {
		quality int
		want    png.CompressionLevel
	}{
		{95, png.DefaultCompression},
		{90, png.DefaultCompression},
		{80, png.DefaultCompression},
		{70, png.DefaultCompression},
		{60, png.BestCompression},
		{0, png.BestCompression},
	}

	for _, tt := range tests {
		if got := getPNGCompressionLevel(tt.quality); got != tt.want {
			t.Errorf("getPNGCompressionLevel(%v) = %v, want %v", tt.quality, got, tt.want)
		}
	}
}

func TestImagePrecisionAndProfiles(t *testing.T) {
	dir := t.TempDir()
	img := image.NewNRGBA64(image.Rect(0, 0, 256, 256))
	img.SetNRGBA64(5, 7, color.NRGBA64{R: 12345, G: 54321, B: 257, A: 32423})
	src := filepath.Join(dir, "original.png")
	f, e := os.Create(src)
	if e != nil {
		t.Fatal(e)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Profile{Fast, Balanced, Maximum} {
		dst := filepath.Join(dir, string(p)+".png")
		if err := (&ImageConverter{}).Convert(t.Context(), src, dst, Options{Profile: p}); err != nil {
			t.Fatal(err)
		}
		result := decodeImage(t, dst)
		if color.NRGBA64Model.Convert(result.At(5, 7)) != img.At(5, 7) {
			t.Fatalf("%s changed a 16-bit pixel", p)
		}
		if info, e := os.Stat(dst); e != nil || info.Size() > 16<<10 {
			t.Fatalf("%s compression ineffective", p)
		}
	}
	// A high quality gradient must remain close after lossy JPEG encoding.
	gradient := image.NewGray(image.Rect(0, 0, 256, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 256; x++ {
			gradient.SetGray(x, y, color.Gray{Y: uint8(x)})
		}
	}
	file := filepath.Join(dir, "gradient.png")
	f, e = os.Create(file)
	if e != nil {
		t.Fatal(e)
	}
	if err := png.Encode(f, gradient); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	p := DefaultManager().PlanBatch(t.Context(), []string{file}, ".jpg", High)[0]
	r := p.Execute(t.Context())
	if r.Status != Warning {
		t.Fatal(r)
	}
	out := decodeImage(t, r.Destination)
	for x := 0; x < 256; x++ {
		v := int(color.GrayModel.Convert(out.At(x, 20)).(color.Gray).Y)
		if v-x > 3 || x-v > 3 {
			t.Fatalf("%d → %d", x, v)
		}
	}
}
