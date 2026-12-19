package converter

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func mediaCommand(t *testing.T, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), requireTool(t, "ffmpeg"), append([]string{"-nostdin", "-v", "error", "-threads", "1", "-filter_threads", "1"}, args...)...)
	var log bytes.Buffer
	cmd.Stderr = &log
	b, err := cmd.Output()
	if err != nil {
		t.Fatalf("ffmpeg %v: %s %v", args, log.String(), err)
	}
	return b
}

func convertChecked(t *testing.T, src, ext string) string {
	t.Helper()
	plan := DefaultManager().PlanBatch(t.Context(), []string{src}, ext, "")[0]
	result := plan.Execute(t.Context())
	if result.Err != nil || !result.Verified {
		t.Fatalf("%s: %+v", ext, result)
	}
	return result.Destination
}

func TestAdvancedAudio(t *testing.T) {
	requireTool(t, "ffprobe")
	for _, c := range []struct {
		name, layout, tones string
		rate                int
	}{
		{"stereo", "stereo", "440|880", 44100},
		{"surround", "5.1", "220|330|440|65|660|770", 48000},
		{"surroundHD", "7.1", "220|330|440|65|660|770|880|990", 96000},
	} {
		t.Run(c.name, func(t *testing.T) {
			frequencies := strings.Split(c.tones, "|")
			for i, f := range frequencies {
				frequencies[i] = "0.1*sin(2*PI*" + f + "*t)"
			}
			in := filepath.Join(t.TempDir(), "surround.wav")
			mediaCommand(t, "-f", "lavfi", "-i", "aevalsrc="+strings.Join(frequencies, "|")+":s="+strconv.Itoa(c.rate)+":c="+c.layout+":d=1.1", "-c:a", "pcm_s24le", in)
			pcm := func(path string) []byte { return mediaCommand(t, "-i", path, "-f", "s24le", "-") }
			original := pcm(in)
			for _, ext := range []string{".flac", ".wav", ".m4a", ".mp3"} {
				t.Run(ext, func(t *testing.T) {
					if ext == ".mp3" && len(frequencies) > 2 {
						p := DefaultManager().PlanBatch(t.Context(), []string{in}, ext, "")[0]
						if p.Err == nil || !strings.Contains(p.Err.Error(), "channel") {
							t.Fatal("incompatible MP3 channel count should fail before encoding")
						}
						if r := p.Execute(t.Context()); r.Code != "preflight" {
							t.Fatal(r)
						}
						if _, e := os.Stat(p.Destination); !os.IsNotExist(e) {
							t.Fatal("invalid downmix published")
						}
						return
					}
					out := convertChecked(t, in, ext)
					probe, e := probeMedia(t.Context(), out)
					if e != nil || len(probe.Audio) != 1 || probe.Audio[0].Channels != len(frequencies) || math.Abs(probe.Duration-1.1) > 0.075 {
						t.Fatal(probe, e)
					}
					if ext == ".wav" || ext == ".flac" {
						if !bytes.Equal(original, pcm(out)) {
							t.Fatal("PCM samples, order or length changed")
						}
					}
				})
			}
		})
	}
}

func frameTimes(t *testing.T, path string) []float64 {
	t.Helper()
	b, e := exec.CommandContext(t.Context(), requireTool(t, "ffprobe"), "-v", "error", "-select_streams", "v:0", "-show_entries", "frame=best_effort_timestamp_time", "-of", "json", path).Output()
	if e != nil {
		t.Fatal(e)
	}
	var info struct {
		Frames []struct {
			Time string `json:"best_effort_timestamp_time"`
		}
	}
	if err := json.Unmarshal(b, &info); err != nil {
		t.Fatal(err)
	}
	var times []float64
	for _, f := range info.Frames {
		v, e := strconv.ParseFloat(f.Time, 64)
		if e != nil {
			t.Fatal(e)
		}
		times = append(times, v)
	}
	return times
}

func TestAdvancedVideo(t *testing.T) {
	requireTool(t, "ffprobe")
	t.Run("VFR", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "timing.mp4")
		mediaCommand(t, "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=30:duration=2", "-vf", `select='lt(n,15)+gte(n,15)*not(mod(n,3))'`, "-fps_mode", "vfr", "-c:v", "libx264", "-threads", "1", src)
		times := frameTimes(t, src)
		if len(times) != 30 || times[20]-times[19] < 0.09 {
			t.Fatalf("bad fixture %v", times)
		}
		for _, ext := range []string{".mp4", ".mov", ".webm", ".mkv"} {
			t.Run(ext, func(t *testing.T) {
				out := convertChecked(t, src, ext)
				actual := frameTimes(t, out)
				if len(times) != len(actual) {
					t.Fatalf("frame count %d -> %d", len(times), len(actual))
				}
				for i, v := range actual {
					if math.Abs(v-times[i]) > 0.002 {
						t.Fatalf("frame %d: %.4f -> %.4f", i, times[i], v)
					}
				}
			})
		}
	})
	t.Run("rotate", func(t *testing.T) {
		dir := t.TempDir()
		raw := filepath.Join(dir, "normal.mp4")
		src := filepath.Join(dir, "rotate.mp4")
		mediaCommand(t, "-f", "lavfi", "-i", "color=black:s=160x90:d=1:r=12", "-vf", "drawbox=x=0:y=0:w=80:h=90:color=white:t=fill", "-c:v", "libx264", "-threads", "1", raw)
		mediaCommand(t, "-display_rotation", "90", "-i", raw, "-c", "copy", src)
		out := convertChecked(t, src, ".webm")
		info, err := probeMedia(t.Context(), out)
		if err != nil || info.Video[0].Width != 90 || info.Video[0].Height != 160 {
			t.Fatal(info, err)
		}
		for _, path := range []string{src, out} {
			pix := mediaCommand(t, "-i", path, "-pix_fmt", "gray", "-f", "rawvideo", "-")
			if len(pix) != 90*160*12 {
				t.Fatal("frame bytes", len(pix))
			}
			for _, off := range []int{0, len(pix) - 90*160} {
				if pix[off+90*20+40] > 20 || pix[off+90*140+40] < 230 {
					t.Fatal("incorrect rotation")
				}
			}
		}
	})
	t.Run("odd", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "odd.mov")
		mediaCommand(t, "-f", "lavfi", "-i", "testsrc=size=161x91:rate=12:duration=1", "-pix_fmt", "yuv444p", "-c:v", "libx264", "-threads", "1", src)
		for _, ext := range []string{".mp4", ".mkv", ".webm", ".mov", ".avi"} {
			t.Run(ext, func(t *testing.T) {
				out := convertChecked(t, src, ext)
				info, e := probeMedia(t.Context(), out)
				w, h := 161, 91
				if ext == ".mkv" {
					w, h = 162, 92
				}
				if e != nil || info.Video[0].Width != w || info.Video[0].Height != h || math.Abs(info.Duration-1) > 1.0/12 || len(frameTimes(t, out)) != 12 {
					t.Fatal(info, e)
				}
			})
		}
	})
}

func TestGIFVariableDelay(t *testing.T) {
	requireTool(t, "ffmpeg")
	requireTool(t, "ffprobe")
	src := filepath.Join(t.TempDir(), "irregular.gif")
	g := gif.GIF{Delay: []int{8, 31, 14, 26}}
	palette := color.Palette{color.Black, color.White, color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	for i := range g.Delay {
		frame := image.NewPaletted(image.Rect(0, 0, 80, 64), palette)
		for j := range frame.Pix {
			frame.Pix[j] = byte(i)
		}
		g.Image = append(g.Image, frame)
	}
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := gif.EncodeAll(f, &g); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{".webm", ".mkv", ".mp4", ".mov"} {
		t.Run(ext, func(t *testing.T) {
			out := convertChecked(t, src, ext)
			actual := frameTimes(t, out)
			if len(actual) != len(g.Delay) {
				t.Fatalf("frame count: %v", actual)
			}
			pos := 0
			for i, d := range g.Delay {
				if math.Abs(actual[i]-float64(pos)/100) > 0.002 {
					t.Errorf("frame %d: %.3f expected %.3f", i, actual[i], float64(pos)/100)
				}
				pos += d
			}
			info, e := probeMedia(t.Context(), out)
			if e != nil || math.Abs(info.Duration-float64(pos)/100) > 0.011 {
				t.Fatal("end time", info, e)
			}
		})
	}
}
