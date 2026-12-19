package converter

import (
	"context"
	"path/filepath"
	"strings"
)

// VideoConverter handles video format conversions using ffmpeg
type VideoConverter struct{}

func (c *VideoConverter) Name() string {
	return "Video Converter (ffmpeg)"
}

func (c *VideoConverter) SupportedSourceExtensions() []string        { return sources(Video) }
func (c *VideoConverter) SupportedTargetFormats(src string) []string { return targets(Video, src) }
func (c *VideoConverter) CanConvert(src, dst string) bool            { return supports(Video, src, dst) }
func (c *VideoConverter) Convert(ctx context.Context, src, target string, opts Options) error {
	return ConvertNew(ctx, c, src, target, opts)
}

func (c *VideoConverter) encode(ctx context.Context, src, target string, opts Options) error {
	m := opts.media
	ext := normalizeExt(filepath.Ext(target))
	// Parse quality setting
	quality := parseVideoQuality(opts)

	// Build ffmpeg arguments
	args := buildFFmpegArgs(src, target, quality)

	if ext == ".webm" {
		in := m.Video[0]
		if in.hasAlpha() || normalizeExt(filepath.Ext(src)) == ".gif" {
			args = append(args[:len(args)-1], "-pix_fmt", "yuva420p", "-auto-alt-ref", "0", target)
		} else if !strings.Contains(in.PixelFormat, "10") && !strings.Contains(in.PixelFormat, "12") {
			args = append(args[:len(args)-1], "-pix_fmt", "yuv420p", target)
		}
		if in.Codec == "vp9" && in.hasAlpha() {
			args = append([]string{"-c:v", "libvpx-vp9"}, args...)
		}
	}
	_, err := runTool(ctx, 0, "ffmpeg", args...)
	return err
}

// videoQuality holds encoding parameters
type videoQuality struct {
	crf     string
	preset  string
	audioBr string
}

// parseVideoQuality extracts quality settings from options
func parseVideoQuality(opts Options) videoQuality {
	q := videoQuality{
		crf:     "23",     // Default CRF (balanced)
		preset:  "medium", // Default preset
		audioBr: "192k",   // Default audio bitrate
	}

	switch opts.profile() {
	case High:
		q.crf = "18"
		q.preset = "slow"
		q.audioBr = "256k"
	case Balanced:
		q.crf = "23"
		q.preset = "medium"
		q.audioBr = "192k"
	case Compact:
		q.crf = "28"
		q.preset = "fast"
		q.audioBr = "128k"
	}
	return q
}

// buildFFmpegArgs constructs optimized ffmpeg arguments
func buildFFmpegArgs(src, target string, quality videoQuality) []string {
	targetLower := strings.ToLower(target)

	// Base arguments: input, overwrite, hide banner
	args := []string{
		"-n", "-nostdin", "-xerror", "-threads", "1", "-filter_threads", "1", "-filter_complex_threads", "1",
		"-hide_banner",
		"-loglevel", "error",
		"-i", src,
	}

	args = append(args, "-map", "0:V:0")
	if !strings.HasSuffix(targetLower, ".gif") {
		args = append(args, "-map", "0:a?")
	}
	args = append(args, "-threads", "1")

	// Format-specific encoding
	switch {
	case strings.HasSuffix(targetLower, ".gif"):
		// GIF encoding with optimized palette
		args = append(args,
			"-vf", "fps=15,scale=480:-1:flags=lanczos,split[s0][s1];[s0]palettegen[p];[s1][p]paletteuse",
			"-loop", "0",
		)

	case strings.HasSuffix(targetLower, ".webm"):
		// VP9 encoding for WebM
		args = append(args,
			"-c:v", "libvpx-vp9",
			"-crf", quality.crf,
			"-b:v", "0",
			"-c:a", "libopus",
			"-b:a", quality.audioBr,
		)

	case strings.HasSuffix(targetLower, ".mp4"):
		// H.264 encoding for MP4
		args = append(args,
			"-c:v", "libx264",
			"-crf", quality.crf,
			"-preset", quality.preset,
			"-c:a", "aac",
			"-b:a", quality.audioBr,
			"-movflags", "+faststart", // Enable streaming
		)

	case strings.HasSuffix(targetLower, ".mkv"):
		// H.265/HEVC for MKV (better compression)
		args = append(args,
			"-c:v", "libx265", "-x265-params", "pools=none:frame-threads=1",
			"-pix_fmt", "yuv420p",
			"-vf", "pad=ceil(iw/2)*2:ceil(ih/2)*2",
			"-crf", quality.crf,
			"-preset", quality.preset,
			"-c:a", "aac",
			"-b:a", quality.audioBr,
		)

	case strings.HasSuffix(targetLower, ".avi"):
		// MPEG-4 for AVI compatibility
		// mpeg4's -q:v uses 1-31 scale (1=best, 31=worst), not CRF
		aviQuality := "5" // default balanced
		switch quality.crf {
		case "18":
			aviQuality = "2"
		case "23":
			aviQuality = "5"
		case "28":
			aviQuality = "8"
		}
		args = append(args,
			"-c:v", "mpeg4",
			"-q:v", aviQuality,
			"-c:a", "mp3",
			"-b:a", quality.audioBr,
		)

	case strings.HasSuffix(targetLower, ".mov"):
		// H.264 for MOV (broad compatibility)
		args = append(args,
			"-c:v", "libx264",
			"-crf", quality.crf,
			"-preset", quality.preset,
			"-c:a", "aac",
			"-b:a", quality.audioBr,
		)

	default:
		// Generic encoding
		args = append(args,
			"-crf", quality.crf,
		)
	}

	// GIF delays use hundredths of a second. Avoid rounding them to the
	// guessed frame rate. B-frame reordering in MOV/MP4 also substitutes
	// the first frame's delay for the last one.
	if strings.EqualFold(filepath.Ext(src), ".gif") {
		switch normalizeExt(filepath.Ext(target)) {
		case ".mp4", ".mov":
			args = append(args, "-bf", "0")
			fallthrough
		case ".webm", ".mkv":
			args = append(args, "-fps_mode", "passthrough", "-enc_time_base:v", "1:100")
		}
	}

	// Older FFmpeg defaults duplicate frames to fill a constant frame rate
	// for MOV and MP4. Preserve the presentation timestamps instead.
	if !strings.EqualFold(filepath.Ext(src), ".gif") && (strings.HasSuffix(targetLower, ".mp4") || strings.HasSuffix(targetLower, ".mov")) {
		args = append(args, "-fps_mode", "passthrough")
	}

	// Add output file
	args = append(args, target)

	return args
}
