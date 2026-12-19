package converter

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/chai2010/webp"
)

func testProfile(t *testing.T) []byte {
	t.Helper()
	if path := os.Getenv("GOLTER_TEST_RGB_ICC"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	// Synthetic header spanning two JPEG APP2 segments for transport tests.
	b := make([]byte, 70000)
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	copy(b[16:], "RGB ")
	copy(b[36:], "acsp")
	return b
}

func exifOrientation(v byte) []byte {
	return []byte{'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, v, 0, 0, 0, 0, 0, 0, 0}
}
func TestDisplayOrientation(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 64, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, color.NRGBA{uint8(25 + 60*(x/32+2*(y/20))), 0, 0, 255})
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 99}); err != nil {
		t.Fatal(err)
	}
	for i, order := range []string{"0123", "1032", "3210", "2301", "0213", "2031", "3120", "1302"} {
		dir := t.TempDir()
		src := filepath.Join(dir, "orientation.jpg")
		exif := exifOrientation(byte(i + 1))
		b := append([]byte{255, 216, 255, 225, 0, byte(len(exif) + 2)}, exif...)
		b = append(b, encoded.Bytes()[2:]...)
		if err := os.WriteFile(src, b, 0600); err != nil {
			t.Fatal(err)
		}
		out := convertChecked(t, src, ".png")
		got := decodeImage(t, out)
		w, h := 64, 40
		if i >= 4 {
			w, h = h, w
		}
		if got.Bounds() != image.Rect(0, 0, w, h) {
			t.Fatal(i+1, got.Bounds())
		}
		for n, c := range order {
			r, _, _, _ := got.At(w/4+(n%2)*w/2, h/4+(n/2)*h/2).RGBA()
			expected := 25 + 60*int(c-'0')
			if d := int(r>>8) - expected; d > 6 || d < -6 {
				t.Fatalf("orientation %d corner %d red %d expected %d", i+1, n, r>>8, expected)
			}
		}
	}
}

func TestProfileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	profile := testProfile(t)
	img := image.NewNRGBA(image.Rect(0, 0, 100, 48))
	img.SetNRGBA(20, 20, color.NRGBA{R: 231, G: 10, B: 50, A: 126})
	var b bytes.Buffer
	if err := webp.Encode(&b, &image.RGBA{Pix: img.Pix, Stride: img.Stride, Rect: img.Rect}, &webp.Options{Lossless: true, Exact: true}); err != nil {
		t.Fatal(err)
	}
	tagged, err := webp.SetMetadata(b.Bytes(), profile, "ICCP")
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "color.webp")
	if e := os.WriteFile(src, tagged, 0600); e != nil {
		t.Fatal(e)
	}
	for i, ext := range []string{".png", ".webp", ".jpg", ".png"} {
		dst := filepath.Join(dir, string(rune('a'+i))+ext)
		opts := Options{}
		if ext == ".webp" {
			opts.Profile = Lossless
		}
		if err := (&ImageConverter{}).Convert(t.Context(), src, dst, opts); err != nil {
			t.Fatal(src, ext, err)
		}
		data, err := os.ReadFile(dst)
		if err != nil {
			t.Fatal(err)
		}
		switch ext {
		case ".webp":
			got, err := webp.GetMetadata(data, "ICCP")
			if err != nil || !bytes.Equal(got, profile) {
				t.Fatal("WebP ICC mismatch", err)
			}
		case ".png":
			decoded, e := png.Decode(bytes.NewReader(data))
			if e != nil {
				t.Fatal(e)
			}
			if i == 0 && color.NRGBAModel.Convert(decoded.At(20, 20)) != img.At(20, 20) {
				t.Fatal("alpha colour mismatch", decoded.At(20, 20))
			}
		case ".jpg":
			if !bytes.Contains(data, []byte("ICC_PROFILE\x00")) {
				t.Fatal("missing JPEG profile")
			}
		}
		src = dst
	}
}
func TestInvalidImageMetadata(t *testing.T) {
	for _, b := range [][]byte{exifOrientation(0), exifOrientation(9), exifOrientation(1)[:20], []byte("II*\x00\xff\xff\xff\xff")} {
		if (&imageMetadata{}).exif(b) == nil {
			t.Fatal("malformed EXIF accepted")
		}
	}
	var m imageMetadata
	if err := m.exif([]byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 1, 18, 0, 3, 0, 0, 0, 1, 0, 6, 0, 0, 0, 0, 0, 0}); err != nil || m.orientation != 6 {
		t.Fatal(err, m.orientation)
	}
}
