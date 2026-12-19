//go:build golterstress

package converter

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-pdf/fpdf"
)

func fingerprint(t *testing.T, path string) string {
	t.Helper()
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	h := sha256.New()
	n, e := io.Copy(h, f)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("%s %d bytes", filepath.Base(path), n)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func largeCSV(t *testing.T, count int) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "source.csv")
	f, e := os.Create(src)
	if e != nil {
		t.Fatal(e)
	}
	w := bufio.NewWriter(f)
	fmt.Fprintln(w, "id,name,note")
	tail := "Çağrı İstanbul," + strings.Repeat("abcdefgh", 9)
	for i := 0; i < count; i++ {
		fmt.Fprintf(w, "%09d,%s-%d\n", i, tail, i)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return src
}
func stressConvert(t *testing.T, in, ext string) string {
	t.Helper()
	start := time.Now()
	path := convertChecked(t, in, ext)
	st, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("%s -> %s %d bytes in %s", filepath.Ext(in), ext, st.Size(), time.Since(start))
	return path
}
func TestLargeJSON(t *testing.T) {
	src := largeCSV(t, 1000000)
	original := fingerprint(t, src)
	data := stressConvert(t, src, ".json")
	if e := os.Rename(data, data+".json"); e != nil {
		t.Fatal(e)
	}
	out := stressConvert(t, data+".json", ".csv")
	if fingerprint(t, out) != original {
		t.Fatal("CSV changed")
	}
}
func TestLargeXLSX(t *testing.T) {
	src := largeCSV(t, 150000)
	original := fingerprint(t, src)
	data := stressConvert(t, src, ".xlsx")
	if e := os.Rename(data, data+".xlsx"); e != nil {
		t.Fatal(e)
	}
	out := stressConvert(t, data+".xlsx", ".csv")
	if fingerprint(t, out) != original {
		t.Fatal("Excel round trip changed cells")
	}
}
func TestLargeCancel(t *testing.T) {
	src := largeCSV(t, 1000000)
	before := fingerprint(t, src)
	for _, ext := range []string{".json", ".xlsx"} {
		for i := 0; i < 3; i++ {
			cancelActive(t, src, ext)
		}
	}
	if fingerprint(t, src) != before {
		t.Fatal("source changed")
	}
}
func cancelActive(t *testing.T, src, ext string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	p := DefaultManager().PlanBatch(ctx, []string{src}, ext, "")[0]
	if p.Err != nil {
		t.Fatal(p.Err)
	}
	done := make(chan Result, 1)
	go func() { done <- p.Execute(ctx) }()
	dir := filepath.Dir(src)
	staging := func() int {
		entries, e := os.ReadDir(dir)
		if e != nil {
			t.Fatal(e)
		}
		n := 0
		for _, f := range entries {
			if strings.HasPrefix(f.Name(), ".golter-") {
				n++
			}
		}
		return n
	}
	deadline := time.After(10 * time.Second)
	for staging() == 0 {
		select {
		case r := <-done:
			t.Fatalf("completed before cancellation: %+v", r)
		case <-deadline:
			t.Fatal("staging timeout")
		case <-time.After(5 * time.Millisecond):
		}
	}
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	cancel()
	select {
	case r := <-done:
		t.Logf("cancel %s in %s", ext, time.Since(start))
		if r.Status != Cancelled || r.Verified || staging() != 0 {
			t.Fatalf("cancellation failed: %+v", r)
		}
		if _, err := os.Stat(p.Destination); !os.IsNotExist(err) {
			t.Fatal("output survived cancellation")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation took over 3 seconds")
	}
}
func TestLargeAudio(t *testing.T) {
	src := filepath.Join(t.TempDir(), "stereo.wav")
	mediaCommand(t, "-f", "lavfi", "-i", "aevalsrc=0.1*sin(440*2*PI*t)|0.1*sin(880*2*PI*t):s=96000:d=600", "-c:a", "pcm_s24le", src)
	fingerprint(t, src)
	out := stressConvert(t, src, ".flac")
	digest := func(path string) string {
		return string(mediaCommand(t, "-i", path, "-c:a", "pcm_s24le", "-f", "hash", "-hash", "sha256", "-"))
	}
	if a, b := digest(src), digest(out); a != b || !strings.HasPrefix(a, "SHA256=") {
		t.Fatal(a, b)
	}
}
func TestLargeVideo(t *testing.T) {
	src := filepath.Join(t.TempDir(), "long.mp4")
	mediaCommand(t, "-f", "lavfi", "-i", "testsrc2=size=854x480:rate=15:duration=180", "-f", "lavfi", "-i", "sine=sample_rate=48000:duration=180", "-c:a", "aac", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", "-crf", "14", src)
	original := fingerprint(t, src)
	for i := 0; i < 3; i++ {
		cancelActive(t, src, ".mp4")
	}
	start := time.Now()
	r := DefaultManager().PlanBatch(t.Context(), []string{src}, ".mp4", Compact)[0].Execute(t.Context())
	if r.Err != nil || !r.Verified {
		t.Fatal(r)
	}
	t.Logf("mp4 output %d bytes in %v", r.OutputSize, time.Since(start))
	info, e := probeMedia(t.Context(), r.Destination)
	if e != nil || len(info.Audio) != 1 || math.Abs(info.Duration-180) > 1.0/15 {
		t.Fatal(info, e)
	}
	times := frameTimes(t, r.Destination)
	if len(times) != 2700 || math.Abs(times[2699]-179.93333) > 0.002 {
		t.Fatal("frame count or timing", len(times))
	}
	if fingerprint(t, src) != original {
		t.Fatal("source changed")
	}
	if err := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-threads", "1", "-i", r.Destination, "-f", "null", "-").Run(); err != nil {
		t.Fatal(err)
	}
}
func TestLargeImage(t *testing.T) {
	src := filepath.Join(t.TempDir(), "large.png")
	img := image.NewNRGBA(image.Rect(0, 0, 6000, 4000))
	for i := range img.Pix {
		img.Pix[i] = byte((i/4 + i/img.Stride*19 + i%4*73) % 251)
	}
	f, e := os.Create(src)
	if e != nil {
		t.Fatal(e)
	}
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	fingerprint(t, src)
	out := stressConvert(t, src, ".png")
	got, ok := decodeImage(t, out).(*image.NRGBA)
	if !ok || img.Rect != got.Rect || sha256.Sum256(img.Pix) != sha256.Sum256(got.Pix) {
		t.Fatal("RGBA changed")
	}
	data := make([]byte, 33)
	f, e = os.Open(src)
	if e != nil {
		t.Fatal(e)
	}
	_, e = io.ReadFull(f, data)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	binary.BigEndian.PutUint32(data[16:], 16001)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	huge := src + ".png"
	if err := os.WriteFile(huge, data, 0600); err != nil {
		t.Fatal(err)
	}
	r := DefaultManager().PlanBatch(t.Context(), []string{huge}, ".jpg", "")[0].Execute(t.Context())
	if r.Err == nil || !strings.Contains(r.Err.Error(), "64 megapixel") {
		t.Fatal(r)
	}
}

func TestLargeBatch(t *testing.T) {
	for _, n := range []int{1, 4, 20} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			files := make([]string, n)
			for i := range files {
				files[i] = largeCSV(t, 50000)
			}
			plans := DefaultManager().PlanBatch(t.Context(), files, ".json", "")
			if BatchSlots(plans) != 1 {
				t.Fatal("large tables must run one at a time")
			}
			start := time.Now()
			var first string
			var total int64
			for i, p := range plans {
				r := p.Execute(t.Context())
				if r.Err != nil || !r.Verified {
					t.Fatal(r)
				}
				total += r.InputSize
				f, e := os.Open(r.Destination)
				if e != nil {
					t.Fatal(e)
				}
				h := sha256.New()
				_, err := io.Copy(h, f)
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
				digest := fmt.Sprintf("%x", h.Sum(nil))
				if i == 0 {
					first = digest
				} else if digest != first {
					t.Fatalf("output differs at job %d", i+1)
				}
			}
			t.Logf("batch %d files %d bytes in %s", n, total, time.Since(start))
		})
	}
}

func TestLargePDF(t *testing.T) {
	reader := requireTool(t, "pdftotext")
	src := filepath.Join(t.TempDir(), "pages.pdf")
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetCompression(false)
	pdf.SetFont("Helvetica", "", 11)
	for i := 1; i <= 500; i++ {
		pdf.AddPage()
		pdf.CellFormat(0, 6, fmt.Sprintf("page-marker-%04d", i), "", 1, "", false, 0, "")
		for j := 0; j < 34; j++ {
			pdf.CellFormat(0, 5, fmt.Sprintf("Golter %04d %02d: structured text on a long document.", i, j), "", 1, "", false, 0, "")
		}
	}
	if e := pdf.OutputFileAndClose(src); e != nil {
		t.Fatal(e)
	}
	before := fingerprint(t, src)
	optimized := stressConvert(t, src, ".pdf")
	text := stressConvert(t, optimized, ".md")
	original, e := exec.CommandContext(t.Context(), reader, "-enc", "UTF-8", "-nopgbrk", src, "-").Output()
	if e != nil {
		t.Fatal(e)
	}
	if strings.Count(string(original), "page-marker-") != 500 || !strings.HasSuffix(readText(t, text), string(original)) {
		t.Fatal("page text changed")
	}
	if fingerprint(t, src) != before {
		t.Fatal("PDF changed")
	}
}

func TestLargeLimit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "large.json")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(maxDocument + 1); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	p := DefaultManager().PlanBatch(t.Context(), []string{file}, ".yaml", "")[0]
	r := p.Execute(t.Context())
	if r.Err == nil || !strings.Contains(r.Err.Error(), "document limit") {
		t.Fatal(r)
	}
	if _, err := os.Stat(r.Destination); !os.IsNotExist(err) {
		t.Fatal("oversized tree published")
	}
}
