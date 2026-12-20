package converter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

type Status string

const (
	Success   Status = "success"
	Warning   Status = "warning"
	Skipped   Status = "skipped"
	Cancelled Status = "cancelled"
	Failed    Status = "failed"
)

type Result struct {
	Source, Destination, Engine string
	Status                      Status
	Code                        string
	Err                         error
	Warnings                    []string
	Duration                    time.Duration
	InputSize, OutputSize       int64
	Verified                    bool
}

type Plan struct {
	Source, Destination, Engine string
	Profile                     Profile
	WAV                         WAVSettings
	Warnings                    []string
	Err                         error
	skip                        bool
	input                       os.FileInfo
	media                       *mediaInfo
	converter                   Converter
}

func Profiles(dst string) []Profile {
	switch normalizeExt(dst) {
	case ".png", ".flac":
		return []Profile{Balanced, Maximum, Fast}
	case ".webp":
		return []Profile{Lossless, Balanced, Compact}
	case ".wav":
		return []Profile{Preserve, Custom}
	case ".gif", ".pdf":
		return nil
	}
	switch Category(dst) {
	case Audio, Video, Image:
		return []Profile{High, Balanced, Compact}
	}
	return nil
}

// CommonProfiles avoids showing controls that only apply to some files.
func CommonProfiles(files []string, target string) []Profile {
	var common []Profile
	for i, file := range files {
		dst := target
		if dst == "" {
			dst = filepath.Ext(file)
		}
		choices := Profiles(dst)
		if i == 0 {
			common = choices
			continue
		}
		common = slices.DeleteFunc(common, func(p Profile) bool { return !slices.Contains(choices, p) })
	}
	return common
}

func outputPath(file, target string) string {
	ext := filepath.Ext(file)
	stem := strings.TrimSuffix(file, ext)
	if target == "" {
		return stem + "_compressed" + ext
	}
	if strings.EqualFold(target, ext) {
		return stem + "_converted" + target
	}
	return stem + target
}

func destinationKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.ToLower(path)
	}
	return path
}

type toolsAvailable struct {
	paths    map[string]bool
	encoders map[string]bool
	err      error
}

func (t *toolsAvailable) has(name string) bool {
	if t.paths == nil {
		t.paths = map[string]bool{}
	}
	if ok, seen := t.paths[name]; seen {
		return ok
	}
	_, e := exec.LookPath(name)
	t.paths[name] = e == nil
	return e == nil
}

func (t *toolsAvailable) checkEncoder(ctx context.Context, ext string) error {
	if t.encoders == nil {
		t.encoders = map[string]bool{}
		var b []byte
		b, t.err = runTool(ctx, 1<<20, "ffmpeg", "-hide_banner", "-encoders")
		for _, line := range strings.Split(string(b), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 1 {
				t.encoders[fields[1]] = true
			}
		}
	}
	if t.err != nil {
		return t.err
	}
	codec := map[string]string{".mp3": "libmp3lame", ".ogg": "libvorbis", ".mkv": "libx265", ".mp4": "libx264", ".mov": "libx264", ".webm": "libvpx-vp9"}[ext]
	if codec == "" {
		codec = expectedCodec[ext]
	}
	if codec != "" && !t.encoders[codec] {
		return fmt.Errorf("FFmpeg encoder %s unavailable", codec)
	}
	return nil
}

func (m *Manager) PlanBatch(ctx context.Context, files []string, target string, profile Profile) []Plan {
	jobs := make([]Plan, len(files))
	for i, src := range files {
		dst := outputPath(src, target)
		jobs[i] = Plan{Source: src, Destination: dst, Profile: profile, Engine: "built-in"}
	}
	return m.prepareBatch(ctx, jobs, false)
}

// Replan reruns input and tool checks without reusing stale file identities.
// Ordinary retries keep the reviewed path, including a previously numbered name.
func (m *Manager) Replan(ctx context.Context, previous []Result, target string, profile Profile, resolve bool) []Plan {
	jobs := make([]Plan, len(previous))
	for i, r := range previous {
		dst := r.Destination
		if resolve || dst == "" {
			dst = outputPath(r.Source, target)
		}
		jobs[i] = Plan{Source: r.Source, Destination: dst, Profile: profile, Engine: "built-in"}
	}
	return m.prepareBatch(ctx, jobs, resolve)
}

func availableName(ctx context.Context, dst string, reserved map[string]int) (string, error) {
	ext := filepath.Ext(dst)
	stem := strings.TrimSuffix(dst, ext)
	for n := 1; ; n++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		name := fmt.Sprintf("%s (%d)%s", stem, n, ext)
		if reserved[destinationKey(name)] != 0 {
			continue
		}
		if _, err := os.Lstat(name); errors.Is(err, os.ErrNotExist) {
			return name, nil
		} else if err != nil {
			return "", err
		}
	}
}

func (m *Manager) prepareBatch(ctx context.Context, jobs []Plan, resolve bool) []Plan {
	counts := make(map[string]int)
	var tools toolsAvailable
	for _, j := range jobs {
		counts[destinationKey(j.Destination)]++
	}
	for i := range jobs {
		j := &jobs[i]
		if ctx.Err() != nil {
			j.Err = ctx.Err()
			continue
		}
		if resolve {
			name, err := availableName(ctx, j.Destination, counts)
			if err != nil {
				j.Err = err
				continue
			}
			j.Destination = name
			counts[destinationKey(name)]++
		}
		if counts[destinationKey(j.Destination)] > 1 {
			j.Err = fmt.Errorf("multiple inputs target %s", j.Destination)
			j.skip = true
			continue
		}
		if _, err := os.Lstat(j.Destination); err == nil {
			j.Err = fmt.Errorf("output already exists: %s", j.Destination)
			j.skip = true
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			j.Err = err
			continue
		}
		j.Err = j.prepare(ctx, m, &tools)
	}
	return jobs
}

func (p *Plan) prepare(ctx context.Context, m *Manager, tools *toolsAvailable) error {
	from, to := normalizeExt(filepath.Ext(p.Source)), normalizeExt(filepath.Ext(p.Destination))
	var err error
	p.converter, err = m.FindConverter(from, to)
	if err != nil {
		return err
	}
	p.input, err = os.Stat(p.Source)
	if err != nil {
		return err
	}
	if !p.input.Mode().IsRegular() {
		return errors.New("expected regular input file")
	}
	if p.input.Size() == 0 {
		return errors.New("empty input")
	}
	profiles := Profiles(to)
	if p.Profile == "" && len(profiles) > 0 {
		p.Profile = profiles[0]
	}
	if p.Profile != "" && !slices.Contains(profiles, p.Profile) {
		return fmt.Errorf("profile %s unsupported for %s", p.Profile, to)
	}
	warn := func(msg string) { p.Warnings = append(p.Warnings, msg) }
	switch Category(from) {
	case Audio, Video:
		p.Engine = "ffmpeg"
		if !tools.has("ffmpeg") || !tools.has("ffprobe") {
			return errors.New("install FFmpeg with ffprobe")
		}
		if e := tools.checkEncoder(ctx, to); e != nil {
			return e
		}
		p.media, err = probeMedia(ctx, p.Source)
		if err != nil {
			return err
		}
		if len(p.media.Video) > 1 || p.media.Other > 0 {
			warn("Only the first video and all supported audio tracks are exported. Subtitles, artwork and attachments may be lost.")
		}
		if len(p.media.Audio) > 0 && to != ".gif" {
			if a := map[string]string{".mkv": "aac", ".mp4": "aac", ".mov": "aac", ".webm": "libopus", ".avi": "libmp3lame"}[to]; a != "" && !tools.encoders[a] {
				return fmt.Errorf("FFmpeg audio encoder %s unavailable", a)
			}
		}
		if to == ".avi" {
			warn("AVI may change variable frame timings.")
		}
		if to == ".gif" {
			warn("Silent GIF, 480 pixels wide, 15 fps and a reduced palette.")
		} else if to != ".wav" && to != ".flac" {
			warn("Lossy re-encoding may change color, audio sample rate and metadata.")
		}
		if len(p.media.Video) > 0 && p.media.Video[0].hasAlpha() && to != ".webm" && to != ".gif" {
			warn("Transparency will be lost.")
		}
		if p.Profile == Custom {
			p.WAV = WAVSettings{48000, 24}
			warn("Custom PCM settings can change sample rate and bit depth.")
		}
		return p.media.checkChannels(to)
	case Image:
		warn("Still image only. EXIF orientation is applied to pixels. RGB ICC profiles are copied. Other metadata is omitted.")
		if to == ".jpg" || to == ".jpeg" {
			warn("JPEG uses lossy 8-bit encoding without transparency.")
		}
		if to == ".webp" {
			warn("WebP exports 8-bit samples.")
			if p.Profile != Lossless {
				warn("Lossy WebP encoding.")
			}
		}
	case Document:
		switch {
		case from == ".docx" || to == ".docx":
			p.Engine = "pandoc"
			if !tools.has("pandoc") {
				return errors.New("DOCX requires Pandoc")
			}
		case from == ".md" && to == ".pdf":
			if tools.has("pandoc") && tools.has("pdflatex") {
				p.Engine = "pandoc"
			} else {
				warn("Built-in PDF uses basic layout and embedded Go fonts.")
			}
		case from == ".pdf" && to == ".md":
			if tools.has("pdftotext") {
				p.Engine = "pdftotext"
			} else {
				warn("Basic PDF extraction. Unicode fonts require Poppler.")
			}
			warn("Text extraction only. No layout or OCR.")
		case from == ".epub" && to == ".pdf" && !tools.has("ebook-convert"):
			warn("Built-in PDF uses text and basic layout.")
		case from == ".epub" && (to == ".html" || to == ".md"):
		case (from == ".md" || from == ".html") && to == ".epub":
		case isEbookExt(from) || isEbookExt(to):
			p.Engine = "ebook-convert"
			if !tools.has("ebook-convert") {
				return errors.New("install Calibre ebook-convert")
			}
		}
		if isEbookExt(from) || isEbookExt(to) || from == ".docx" || to == ".docx" || from == ".html" || from == ".md" {
			warn("Document conversion may change styling, images, links and metadata.")
		}
		if from == ".xlsx" {
			f, e := excelize.OpenFile(p.Source)
			if e != nil {
				return e
			}
			sheets := f.GetSheetList()
			if e = f.Close(); e != nil {
				return e
			}
			if len(sheets) == 0 {
				return errors.New("no worksheets")
			}
			warn(fmt.Sprintf("Sheet %q only (%d total). Exported values omit formulas and styles.", sheets[0], len(sheets)))
		}
		if from == ".csv" && to == ".json" {
			warn("CSV fields are exported as strings. Blank column names use positional keys.")
		}
		if from == ".json" && (to == ".csv" || to == ".xlsx") {
			warn("Table cells use text. Nested values are JSON strings.")
		}
		if to == ".xml" {
			warn("XML uses named elements and text values. Types and array shape may change.")
		}
		if to == ".toml" || from == ".toml" {
			warn("TOML uses signed 64-bit integers and floating-point decimals. Date types may change.")
		}
	}
	return nil
}

func (p Plan) Execute(ctx context.Context) (r Result) {
	start := time.Now()
	defer func() { r.Duration = time.Since(start) }()
	r = Result{Source: p.Source, Destination: p.Destination, Engine: p.Engine, Warnings: slices.Clone(p.Warnings), Err: p.Err}
	if p.input != nil {
		r.InputSize = p.input.Size()
	}
	switch {
	case p.skip:
		r.Status = Skipped
		r.Code = "conflict"
		return
	case ctx.Err() != nil:
		r.Err = ctx.Err()
	case r.Err != nil:
		r.Code = "preflight"
	case p.converter == nil || p.input == nil:
		r.Err = errors.New("unprepared plan")
	default:
		info, e := os.Stat(p.Source)
		if e != nil {
			r.Err = e
		} else if !os.SameFile(info, p.input) || info.Size() != p.input.Size() || !info.ModTime().Equal(p.input.ModTime()) {
			r.Err = errors.New("input changed since preflight")
			r.Code = "changed"
		} else {
			r.Err = ConvertNew(ctx, p.converter, p.Source, p.Destination, Options{Profile: p.Profile, WAV: p.WAV, media: p.media, engine: p.Engine})
		}
	}
	if r.Err != nil {
		r.Status = Failed
		if r.Code == "" {
			r.Code = "conversion"
		}
		if errors.Is(r.Err, context.Canceled) || errors.Is(r.Err, context.DeadlineExceeded) {
			r.Status = Cancelled
			r.Code = "cancelled"
		}
		if errors.Is(r.Err, os.ErrExist) {
			r.Status = Skipped
			r.Code = "conflict"
		}
		return
	}
	r.Status = Success
	r.Verified = true
	if info, e := os.Stat(p.Destination); e == nil {
		r.OutputSize = info.Size()
		if strings.EqualFold(filepath.Ext(p.Source), filepath.Ext(p.Destination)) && r.OutputSize > r.InputSize {
			r.Warnings = append(r.Warnings, "Output grew in size.")
		}
	}
	if len(r.Warnings) > 0 {
		r.Status = Warning
	}
	return
}

// BatchSlots is the shared scheduling policy for the TUI and other callers.
func BatchSlots(plans []Plan) int {
	for _, p := range plans {
		if p.Err != nil {
			continue
		}
		from, to := filepath.Ext(p.Source), filepath.Ext(p.Destination)
		if !supports(Data, from, to) || normalizeExt(to) == ".xlsx" || normalizeExt(from) == ".xlsx" || normalizeExt(from) == ".csv" || p.input == nil || p.input.Size() > 1<<20 {
			return 1
		}
	}
	return min(4, len(plans))
}
