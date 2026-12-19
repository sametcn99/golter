package converter

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	goepub "github.com/bmaupin/go-epub"
	"github.com/pelletier/go-toml/v2"
	"github.com/xuri/excelize/v2"
	"gopkg.in/yaml.v3"
)

// Snapshot is independent of the production registry. Removing a route must
// fail this test until its contract and documentation are explicitly reviewed.
func contracts(t *testing.T) map[string][]string {
	expected := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(readText(t, "testdata/routes.txt")), "\n") {
		parts := strings.Fields(line)
		expected[parts[0]] = parts[1:]
	}
	return expected
}

func TestRouteContract(t *testing.T) {
	m := DefaultManager()
	expected := contracts(t)
	if len(expected) != 32 || len(m.SupportedExtensions()) != len(expected) {
		t.Fatal("source list changed")
	}
	total := 0
	for _, src := range m.SupportedExtensions() {
		targets := m.GetSupportedTargetFormats(src)
		if !slices.Equal(targets, expected[src]) || len(targets) == 0 {
			t.Fatal(src, targets, expected[src])
		}
		for _, dst := range targets {
			total++
			t.Run(src+"->"+dst, func(t *testing.T) {
				if _, err := m.FindConverter(src, dst); err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				file := filepath.Join(dir, "input"+src)
				put(t, file, "")
				p := m.PlanBatch(t.Context(), []string{file}, dst, "")[0]
				r := p.Execute(t.Context())
				if r.Status != Failed || r.Code != "preflight" || !strings.Contains(r.Err.Error(), "empty input") {
					t.Fatalf("%+v", r)
				}
				if _, err := os.Stat(r.Destination); !os.IsNotExist(err) {
					t.Fatal("empty input was published")
				}
			})
		}
	}
	if total != 154 {
		t.Fatal(total)
	}
	if m.Register(&ImageConverter{}) == nil {
		t.Error("duplicate registration")
	}
}

// The other positive directions use the exhaustive media and ebook suites.
func TestContentRoute(t *testing.T) {
	m := DefaultManager()
	for src, targets := range contracts(t) {
		switch src {
		case ".csv", ".xlsx", ".json", ".yaml", ".yml", ".toml", ".xml", ".docx", ".pdf":
		default:
			continue
		}
		for _, dst := range targets {
			t.Run(src+"->"+dst, func(t *testing.T) {
				dir := t.TempDir()
				in := filepath.Join(dir, "source"+src)
				const marker = "Golter"
				switch src {
				case ".json":
					put(t, in, `{"name":"Golter"}`)
				case ".yaml", ".yml":
					put(t, in, "name: Golter\n")
				case ".xml":
					put(t, in, "<name>Golter</name>")
				case ".toml":
					put(t, in, "name = \"Golter\"\n")
				case ".csv":
					put(t, in, "name\nGolter\n")
				case ".xlsx":
					f := excelize.NewFile()
					defer f.Close()
					if e := f.SetSheetRow("Sheet1", "A1", &[]string{"name"}); e != nil {
						t.Fatal(e)
					}
					if e := f.SetCellStr("Sheet1", "A2", marker); e != nil {
						t.Fatal(e)
					}
					if e := f.SaveAs(in); e != nil {
						t.Fatal(e)
					}
				case ".pdf":
					createTestPDF(t, in)
				case ".docx":
					cmd := exec.Command(requireTool(t, "pandoc"), "-f", "markdown", "-o", in)
					cmd.Stdin = strings.NewReader(marker + " İstanbul Çağrı")
					if b, e := cmd.CombinedOutput(); e != nil {
						t.Fatal(e, string(b))
					}
				}
				original := readText(t, in)
				plan := m.PlanBatch(t.Context(), []string{in}, dst, "")[0]
				r := plan.Execute(t.Context())
				if r.Err != nil || !r.Verified || readText(t, in) != original {
					t.Fatal(r)
				}
				path := r.Destination
				if src == ".pdf" {
					if dst == ".pdf" {
						b, e := exec.Command(requireTool(t, "pdftotext"), "-enc", "UTF-8", path, "-").Output()
						if e != nil || !bytes.Contains(b, []byte("Hello World")) {
							t.Fatal(string(b), e)
						}
					} else {
						assertText(t, path, "Hello World")
					}
					return
				}
				if dst == ".xlsx" {
					f, e := excelize.OpenFile(path)
					if e != nil {
						t.Fatal(e)
					}
					defer f.Close()
					if s, e := f.GetCellValue("Sheet1", "A2"); e != nil || s != marker {
						t.Fatal(s, e)
					}
					return
				}
				data := []byte(readText(t, path))
				var obj map[string]any
				switch dst {
				case ".json":
					if src == ".xlsx" || src == ".csv" {
						var rows []map[string]any
						if e := json.Unmarshal(data, &rows); e != nil || len(rows) != 1 {
							t.Fatal(rows, e)
						}
						obj = rows[0]
					} else if e := json.Unmarshal(data, &obj); e != nil {
						t.Fatal(e)
					}
				case ".toml":
					if e := toml.Unmarshal(data, &obj); e != nil {
						t.Fatal(e)
					}
				case ".yml", ".yaml":
					if e := yaml.Unmarshal(data, &obj); e != nil {
						t.Fatal(e)
					}
				case ".xml":
					var s string
					if e := xml.Unmarshal(data, &s); e != nil || s != marker {
						t.Fatal(s, e)
					}
					return
				case ".csv":
					if string(data) != "name\nGolter\n" {
						t.Fatal(string(data))
					}
					return
				default:
					assertText(t, path, marker)
					if src == ".docx" {
						assertText(t, path, "İstanbul")
						assertText(t, path, "Çağrı")
					}
					return
				}
				if obj["name"] != marker {
					t.Fatal(obj)
				}
			})
		}
	}
}

func TestUnicodeBook(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "valid.epub")
	b := goepub.NewEpub("Title")
	const text = "İstanbul İİİİİİİİİİ Son"
	for _, v := range []string{text, "SECOND"} {
		if _, err := b.AddSection("<p>"+v+"</p>", "Part", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Write(src); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(dir, "broken.epub")
	z, e := zip.OpenReader(src)
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	f, e := os.Create(broken)
	if e != nil {
		t.Fatal(e)
	}
	w := zip.NewWriter(f)
	for _, item := range z.File {
		if strings.Contains(item.Name, "section0002") {
			continue
		}
		if err := w.Copy(item); err != nil {
			t.Fatal(err)
		}
	}
	if e = w.Close(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", dir)
	for _, ext := range []string{".md", ".html", ".pdf"} {
		c := &DocumentConverter{}
		if ext != ".pdf" {
			dst := filepath.Join(dir, "ok"+ext)
			if err := c.Convert(t.Context(), src, dst, Options{}); err != nil {
				t.Fatal(err)
			}
			s := readText(t, dst)
			if !strings.Contains(s, text) || strings.Index(s, "SECOND") < strings.Index(s, text) {
				t.Fatal(s)
			}
		}
		dst := filepath.Join(dir, "fail"+ext)
		if err := c.Convert(t.Context(), broken, dst, Options{}); err == nil || !strings.Contains(err.Error(), "section 2") {
			for _, i := range z.File {
				t.Log(i.Name)
			}
			t.Fatal(err)
		}
		if _, e := os.Stat(dst); !os.IsNotExist(e) {
			t.Fatal(e)
		}
	}
}

func TestPDFTextAndEntities(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "input.md")
	out := filepath.Join(dir, "doc.pdf")
	const text = "İstanbul Çağrı & İzmir < 7"
	put(t, src, text)
	c := &DocumentConverter{}
	if err := c.Convert(t.Context(), src, out, Options{engine: "built-in"}); err != nil {
		t.Fatal(err)
	}
	t.Run("restricted", func(t *testing.T) {
		t.Setenv("PATH", dir)
		if err := c.Convert(t.Context(), out, filepath.Join(dir, "limited.md"), Options{}); err == nil || !strings.Contains(err.Error(), "Poppler") {
			t.Fatal(err)
		}
	})
	t.Run("Poppler", func(t *testing.T) {
		tool := requireTool(t, "pdftotext")
		data, err := exec.Command(tool, "-enc", "UTF-8", out, "-").Output()
		if err != nil || !strings.Contains(string(data), text) {
			t.Fatal(string(data), err)
		}
		back := filepath.Join(dir, "back.md")
		if e := c.Convert(t.Context(), out, back, Options{}); e != nil {
			t.Fatal(e)
		}
		assertText(t, back, text)
	})
}

func TestWebMAlphaAndMotion(t *testing.T) {
	tool := requireTool(t, "ffmpeg")
	requireTool(t, "ffprobe")
	for _, a := range []uint8{0, 255} {
		for _, q := range []Profile{High, Balanced, Compact} {
			t.Run(fmt.Sprint(a, "-", q), func(t *testing.T) {
				dir := t.TempDir()
				src := filepath.Join(dir, "in.gif")
				pal := color.Palette{color.NRGBA{A: a}, color.White}
				anim := &gif.GIF{Delay: []int{10, 10}}
				for _, left := range []int{16, 40} {
					frame := image.NewPaletted(image.Rect(0, 0, 65, 63), pal)
					for y := 16; y < 48; y++ {
						for x := left; x < left+16; x++ {
							frame.SetColorIndex(x, y, 1)
						}
					}
					anim.Image = append(anim.Image, frame)
				}
				f, e := os.Create(src)
				if e != nil {
					t.Fatal(e)
				}
				if err := gif.EncodeAll(f, anim); err != nil {
					t.Fatal(err)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
				plan := DefaultManager().PlanBatch(t.Context(), []string{src}, ".webm", q)[0]
				r := plan.Execute(t.Context())
				if r.Err != nil {
					t.Fatal(r.Err)
				}
				raw, e := exec.Command(tool, "-v", "error", "-c:v", "libvpx-vp9", "-i", r.Destination, "-fps_mode", "passthrough", "-pix_fmt", "rgba", "-f", "rawvideo", "-").Output()
				const size = 65 * 63 * 4
				if e != nil || len(raw) != 2*size {
					t.Fatal(e, len(raw))
				}
				if raw[3] != a || raw[4*(31*65+24)+3] != 255 || raw[size+4*(31*65+48)+3] != 255 || raw[4*(31*65+24)] < 200 || raw[size+4*(31*65+48)] < 200 {
					t.Fatal("unexpected alpha or motion")
				}
			})
		}
	}
}

func TestMediaPreservation(t *testing.T) {
	tool := requireTool(t, "ffmpeg")
	requireTool(t, "ffprobe")
	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command(tool, append([]string{"-v", "error", "-threads", "1"}, args...)...)
		b, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatal(string(b), e)
		}
		return b
	}
	dir := t.TempDir()
	wav := filepath.Join(dir, "input.wav")
	run("-f", "lavfi", "-i", "sine=sample_rate=96000:duration=0.4", "-c:a", "pcm_s24le", wav)
	pcm := func(path string) []byte { return run("-i", path, "-f", "s24le", "-") }
	for _, ext := range []string{".wav", ".flac"} {
		r := DefaultManager().PlanBatch(t.Context(), []string{wav}, ext, "")[0].Execute(t.Context())
		if r.Err != nil || !bytes.Equal(pcm(wav), pcm(r.Destination)) {
			t.Fatal("PCM mismatch", r)
		}
	}
	src := filepath.Join(dir, "tracks.mkv")
	run("-f", "lavfi", "-i", "testsrc=duration=0.5:size=64x64:rate=10", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.5", "-f", "lavfi", "-i", "sine=frequency=880:duration=0.5", "-map", "0:v", "-map", "1:a", "-map", "2:a", "-c:v", "libx264", "-threads", "1", "-c:a", "aac", src)
	r := DefaultManager().PlanBatch(t.Context(), []string{src}, ".mp4", High)[0].Execute(t.Context())
	if r.Err != nil {
		t.Fatal(r)
	}
	info, e := probeMedia(t.Context(), r.Destination)
	if e != nil || len(info.Audio) != 2 || info.Duration < .4 || info.Duration > .6 {
		t.Fatal(info, e)
	}
}

func TestPreflightAndPublication(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "music.wav")
	put(t, src, "placeholder")
	t.Setenv("PATH", dir)
	m := DefaultManager()
	job := m.PlanBatch(t.Context(), []string{src}, ".mp3", "")[0]
	if job.Err == nil || !strings.Contains(job.Err.Error(), "FFmpeg") {
		t.Fatal(job)
	}
	src = filepath.Join(dir, "a.xml")
	put(t, src, "<x>text</x>")
	job = m.PlanBatch(t.Context(), []string{src}, ".json", "")[0]
	put(t, src, "<x>different</x>")
	if r := job.Execute(t.Context()); r.Code != "changed" {
		t.Fatal(r)
	}
	job = m.PlanBatch(t.Context(), []string{src}, ".json", "")[0]
	put(t, job.Destination, "original")
	if r := job.Execute(t.Context()); r.Status != Skipped || readText(t, r.Destination) != "original" {
		t.Fatal(r)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r := job.Execute(ctx); r.Status != Cancelled {
		t.Fatal(r)
	}
}

func TestBuiltinDocumentRoute(t *testing.T) {
	for _, ext := range []string{".md", ".html", ".epub"} {
		for _, dst := range []string{".md", ".html", ".epub", ".pdf"} {
			c := &DocumentConverter{}
			if !c.CanConvert(ext, dst) {
				continue
			}
			t.Run(ext+"->"+dst, func(t *testing.T) {
				dir := t.TempDir()
				src := filepath.Join(dir, "book"+ext)
				out := filepath.Join(dir, "out"+dst)
				var reader string
				if dst == ".pdf" {
					reader = requireTool(t, "pdftotext")
				}
				t.Setenv("PATH", dir)
				switch ext {
				case ".md":
					put(t, src, "# Hello World")
				case ".html":
					put(t, src, "<html><body><h1>Hello World</h1></body></html>")
				case ".epub":
					createTestEPUB(t, src)
				}
				if err := c.Convert(t.Context(), src, out, Options{}); err != nil {
					t.Fatal(err)
				}
				switch dst {
				case ".pdf":
					b, e := exec.Command(reader, "-enc", "UTF-8", out, "-").Output()
					if e != nil || !strings.Contains(strings.Join(strings.Fields(string(b)), " "), "Hello World") {
						t.Fatal(string(b), e)
					}
				case ".epub":
					var content string
					err := walkEPUB(t.Context(), out, func(s string) error { content += s; return nil })
					if err != nil || !strings.Contains(content, "Hello World") {
						t.Fatal(content, err)
					}
				default:
					assertText(t, out, "Hello World")
				}
			})
		}
	}
}

func TestCustomPCM(t *testing.T) {
	tool := requireTool(t, "ffmpeg")
	requireTool(t, "ffprobe")
	dir := t.TempDir()
	src := filepath.Join(dir, "source.wav")
	if b, e := exec.Command(tool, "-v", "error", "-f", "lavfi", "-i", "sine=sample_rate=96000:duration=0.1", "-c:a", "pcm_s24le", src).CombinedOutput(); e != nil {
		t.Fatal(string(b), e)
	}
	p := DefaultManager().PlanBatch(t.Context(), []string{src}, ".wav", Custom)[0]
	p.WAV = WAVSettings{44100, 16}
	r := p.Execute(t.Context())
	if r.Err != nil || r.Status != Warning {
		t.Fatal(r)
	}
	out, e := probeMedia(t.Context(), r.Destination)
	if e != nil || out.Audio[0].Rate != "44100" || out.Audio[0].Bits != 16 {
		t.Fatal(out, e)
	}
}

func TestFirstWorksheetWarning(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "two.xlsx")
	f := excelize.NewFile()
	defer f.Close()
	for _, name := range []string{"Sheet1", "Second"} {
		if name != "Sheet1" {
			if _, err := f.NewSheet(name); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.SetCellValue(name, "A1", "number"); err != nil {
			t.Fatal(err)
		}
		if err := f.SetCellValue(name, "A2", name); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.SaveAs(src); err != nil {
		t.Fatal(err)
	}
	p := DefaultManager().PlanBatch(t.Context(), []string{src}, ".csv", "")[0]
	if !strings.Contains(strings.Join(p.Warnings, " "), "2 total") {
		t.Fatal(p)
	}
	r := p.Execute(t.Context())
	if r.Status != Warning || readText(t, r.Destination) != "number\nSheet1\n" {
		t.Fatal(r)
	}
}

func TestLosslessTableBoundary(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "book.csv")
	put(t, src, "name,code\nİstanbul,001\nİzmir,002\n")
	c := &DocumentConverter{}
	out := filepath.Join(dir, "book.xlsx")
	if e := c.Convert(t.Context(), src, out, Options{}); e != nil {
		t.Fatal(e)
	}
	back := filepath.Join(dir, "again.csv")
	if e := c.Convert(t.Context(), out, back, Options{}); e != nil || readText(t, src) != readText(t, back) {
		t.Fatal(e)
	}
}
