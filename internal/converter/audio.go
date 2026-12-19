package converter

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// AudioConverter handles audio format conversions using ffmpeg
type AudioConverter struct{}

func (c *AudioConverter) Name() string {
	return "Audio Converter (ffmpeg)"
}

func (c *AudioConverter) SupportedSourceExtensions() []string        { return sources(Audio) }
func (c *AudioConverter) SupportedTargetFormats(src string) []string { return targets(Audio, src) }
func (c *AudioConverter) CanConvert(src, dst string) bool            { return supports(Audio, src, dst) }
func (c *AudioConverter) Convert(ctx context.Context, src, target string, opts Options) error {
	return ConvertNew(ctx, c, src, target, opts)
}

func (c *AudioConverter) encode(ctx context.Context, src, target string, opts Options) error {
	m := opts.media
	ext := normalizeExt(filepath.Ext(target))
	// Parse quality setting
	quality := parseAudioQuality(opts)

	// Build ffmpeg arguments
	args := buildAudioFFmpegArgs(src, target, quality)

	if ext == ".wav" {
		codec := "pcm_s16le"
		a := m.Audio[0]
		switch {
		case strings.HasPrefix(a.Codec, "pcm_f64"):
			codec = "pcm_f64le"
		case strings.HasPrefix(a.Codec, "pcm_f32"):
			codec = "pcm_f32le"
		case a.bits() > 24:
			codec = "pcm_s32le"
		case a.bits() > 16:
			codec = "pcm_s24le"
		case a.bits() == 8:
			codec = "pcm_u8"
		}
		if opts.Profile == Custom {
			codec = fmt.Sprintf("pcm_s%dle", opts.WAV.Bits)
			args = append(args[:len(args)-1], "-ar", fmt.Sprint(opts.WAV.Rate), target)
		}
		for i, arg := range args {
			if arg == "-c:a" {
				args[i+1] = codec
			}
		}
	}
	if ext == ".flac" {
		level := "5"
		switch opts.profile() {
		case Fast:
			level = "0"
		case Maximum:
			level = "12"
		}
		args = append(args[:len(args)-1], "-compression_level", level, target)
	}
	_, err := runTool(ctx, 0, "ffmpeg", args...)
	return err
}

// audioQuality holds audio encoding parameters
type audioQuality struct {
	bitrate    string
	sampleRate string
}

// parseAudioQuality extracts quality settings from options
func parseAudioQuality(opts Options) audioQuality {
	q := audioQuality{
		bitrate:    "192k",  // Default bitrate
		sampleRate: "44100", // CD quality
	}

	switch opts.profile() {
	case High:
		q.bitrate = "320k"
		q.sampleRate = "48000"
	case Balanced:
		q.bitrate = "192k"
		q.sampleRate = "44100"
	case Compact:
		q.bitrate = "128k"
		q.sampleRate = "44100"
	}
	return q
}

// buildAudioFFmpegArgs constructs optimized ffmpeg arguments for audio
func buildAudioFFmpegArgs(src, target string, quality audioQuality) []string {
	targetLower := strings.ToLower(target)

	// Base arguments
	args := []string{
		"-n", "-nostdin", "-xerror", "-threads", "1", "-filter_threads", "1", "-filter_complex_threads", "1",
		"-hide_banner",
		"-loglevel", "error",
		"-i", src, "-map", "0:a",
		"-threads", "1",
	}

	// Format-specific encoding
	switch {
	case strings.HasSuffix(targetLower, ".mp3"):
		// MP3 encoding with LAME
		args = append(args,
			"-c:a", "libmp3lame",
			"-b:a", quality.bitrate,
			"-ar", quality.sampleRate,
		)

	case strings.HasSuffix(targetLower, ".ogg"):
		// Vorbis encoding for OGG
		args = append(args,
			"-c:a", "libvorbis",
			"-b:a", quality.bitrate,
			"-ar", quality.sampleRate,
		)

	case strings.HasSuffix(targetLower, ".flac"):
		// FLAC is lossless - no bitrate needed
		args = append(args,
			"-c:a", "flac",
		)

	case strings.HasSuffix(targetLower, ".wav"):
		// PCM for WAV
		args = append(args,
			"-c:a", "pcm_s16le",
		)

	case strings.HasSuffix(targetLower, ".m4a"):
		// AAC for M4A
		args = append(args,
			"-c:a", "aac",
			"-b:a", quality.bitrate,
			"-ar", quality.sampleRate,
		)

	case strings.HasSuffix(targetLower, ".aac"):
		// AAC encoding
		args = append(args,
			"-c:a", "aac",
			"-b:a", quality.bitrate,
			"-ar", quality.sampleRate,
		)

	default:
		// Generic audio encoding
		args = append(args,
			"-b:a", quality.bitrate,
		)
	}

	// Add output file
	args = append(args, target)

	return args
}

// WAVSettings selects explicit PCM output. Preserve remains the default.
type WAVSettings struct{ Rate, Bits int }

var wavRates = []int{44100, 48000, 88200, 96000, 192000}
var wavDepths = []int{16, 24, 32}

func (w WAVSettings) valid() bool {
	return slices.Contains(wavRates, w.Rate) && slices.Contains(wavDepths, w.Bits)
}

func (w WAVSettings) String() string { return fmt.Sprintf("%d Hz / %d bit", w.Rate, w.Bits) }
func (w WAVSettings) Next(forward bool) WAVSettings {
	n := len(wavDepths)
	size := len(wavRates) * n
	i := slices.Index(wavRates, w.Rate)*n + slices.Index(wavDepths, w.Bits)
	if forward {
		i++
	} else {
		i--
	}
	i = (i + size) % size
	return WAVSettings{wavRates[i/n], wavDepths[i%n]}
}
