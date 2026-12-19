package converter

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
)

type mediaStream struct {
	Kind                    string `json:"codec_type"`
	Codec                   string `json:"codec_name"`
	Rate                    string `json:"sample_rate"`
	Bits                    int    `json:"bits_per_sample"`
	RawBits                 string `json:"bits_per_raw_sample"`
	PixelFormat             string `json:"pix_fmt"`
	Width, Height, Channels int
	Tags                    map[string]string
	Disposition             struct {
		Cover int `json:"attached_pic"`
	}
}

type mediaInfo struct {
	Video, Audio []mediaStream
	Other        int
	Duration     float64
}

func probeMedia(ctx context.Context, file string) (*mediaInfo, error) {
	b, e := runTool(ctx, 2<<20, "ffprobe", "-v", "error", "-show_entries", "stream=codec_type,codec_name,sample_rate,bits_per_sample,bits_per_raw_sample,width,height,channels,pix_fmt:stream_disposition=attached_pic:stream_tags=alpha_mode:format=duration", "-of", "json", "-i", file)
	if e != nil {
		return nil, e
	}
	var info struct {
		Streams []mediaStream
		Format  struct{ Duration string }
	}
	if e = json.Unmarshal(b, &info); e != nil {
		return nil, e
	}
	m := &mediaInfo{}
	m.Duration, _ = strconv.ParseFloat(info.Format.Duration, 64)
	for _, s := range info.Streams {
		switch {
		case s.Kind == "audio":
			m.Audio = append(m.Audio, s)
		case s.Kind == "video" && s.Disposition.Cover == 0:
			m.Video = append(m.Video, s)
		default:
			m.Other++
		}
	}
	if (Category(filepath.Ext(file)) == Audio && len(m.Audio) == 0) || (Category(filepath.Ext(file)) == Video && len(m.Video) == 0) {
		return nil, fmt.Errorf("missing %s stream", Category(filepath.Ext(file)))
	}
	return m, nil
}

func (s mediaStream) hasAlpha() bool {
	p := s.PixelFormat
	return strings.HasPrefix(p, "yuva") || strings.HasPrefix(p, "gbrap") || strings.Contains(p, "rgba") || strings.Contains(p, "bgra") || strings.Contains(p, "argb") || s.Tags["ALPHA_MODE"] == "1" || s.Tags["alpha_mode"] == "1"
}

func (s mediaStream) bits() int {
	v, _ := strconv.Atoi(s.RawBits)
	return max(v, s.Bits)
}

var expectedCodec = map[string]string{".mp3": "mp3", ".ogg": "vorbis", ".aac": "aac", ".m4a": "aac", ".flac": "flac", ".mp4": "h264", ".mov": "h264", ".mkv": "hevc", ".webm": "vp9", ".avi": "mpeg4", ".gif": "gif"}

// Reject implicit downmixes before spawning an encoder.
func (m *mediaInfo) checkChannels(ext string) error {
	if ext == ".wav" && len(m.Audio) != 1 {
		return fmt.Errorf("WAV needs one audio track")
	}
	if ext == ".mp3" || ext == ".avi" {
		for i, a := range m.Audio {
			if a.Channels > 2 {
				return fmt.Errorf("audio track %d has %d channels; MP3 supports at most two channels. Choose a multichannel format", i+1, a.Channels)
			}
		}
	}
	return nil
}

func validateMedia(ctx context.Context, opts Options, path string) error {
	src := opts.media
	out, err := probeMedia(ctx, path)
	if err != nil {
		return err
	}
	ext := normalizeExt(filepath.Ext(path))
	if src == nil {
		return fmt.Errorf("missing source probe")
	}
	if out.Duration <= 0 || math.IsNaN(out.Duration) || math.IsInf(out.Duration, 0) {
		return fmt.Errorf("invalid media duration")
	}
	tolerance := math.Max(0.35, src.Duration*.02)
	if len(src.Video) > 0 && src.Video[0].Codec == "gif" && ext != ".gif" && ext != ".avi" {
		tolerance = 0.011
	}
	if src.Duration > 0 && math.Abs(out.Duration-src.Duration) > tolerance {
		return fmt.Errorf("duration changed from %.3f to %.3f seconds", src.Duration, out.Duration)
	}
	if Category(ext) == Video {
		if len(out.Video) != 1 || out.Video[0].Codec != expectedCodec[ext] || out.Video[0].Width < 1 || out.Video[0].Height < 1 {
			return fmt.Errorf("unexpected video codec or dimensions")
		}
		in, v := src.Video[0], out.Video[0]
		w, h := in.Width, in.Height
		if ext == ".mkv" {
			w += w % 2
			h += h % 2
		}
		if ext != ".gif" && !((w == v.Width && h == v.Height) || (h == v.Width && w == v.Height)) {
			return fmt.Errorf("unexpected video size %dx%d", v.Width, v.Height)
		}
		if ext == ".webm" && in.hasAlpha() && !v.hasAlpha() {
			return fmt.Errorf("missing WebM alpha plane")
		}
	}
	if ext == ".gif" {
		return nil
	}
	if len(src.Audio) != len(out.Audio) {
		return fmt.Errorf("audio stream count changed from %d to %d", len(src.Audio), len(out.Audio))
	}
	for i, a := range out.Audio {
		in := src.Audio[i]
		if a.Channels != in.Channels {
			return fmt.Errorf("audio %d channel count changed", i+1)
		}
		if Category(ext) == Audio && ext != ".wav" && a.Codec != expectedCodec[ext] {
			return fmt.Errorf("unexpected audio codec %s", a.Codec)
		}
		if ext == ".wav" && !strings.HasPrefix(a.Codec, "pcm_") {
			return fmt.Errorf("unexpected WAV codec %s", a.Codec)
		}
		if ext == ".wav" && opts.Profile == Custom {
			if a.Rate != strconv.Itoa(opts.WAV.Rate) || a.bits() != opts.WAV.Bits {
				return fmt.Errorf("WAV export differs from selected settings")
			}
			continue
		}
		if (ext == ".wav" || ext == ".flac") && (in.Rate != a.Rate || in.bits() > a.bits()) {
			return fmt.Errorf("audio precision or sample rate reduced")
		}
	}
	return nil
}
