package converter

import (
	"slices"
	"strings"
)

type Family string

const (
	Image    Family = "image"
	Video    Family = "video"
	Audio    Family = "audio"
	Document Family = "document"
	Data     Family = "data"
)

// Rows describe the visible routes. Aliases are accepted at lookup time.
type formatGroup struct {
	family          Family
	inputs, outputs []string
	excludeSelf     bool
}

func group(f Family, in, out string) formatGroup {
	return formatGroup{f, strings.Fields(in), strings.Fields(out), false}
}

const audioFormats = ".mp3 .wav .ogg .flac .m4a .aac"
const videoFormats = ".mp4 .avi .mkv .webm .gif .mov"

var formats = []formatGroup{
	group(Image, ".jpg .jpeg .png .webp", ".jpg .png .webp"),
	group(Audio, audioFormats, audioFormats),
	group(Video, videoFormats, videoFormats),
	group(Document, ".pdf", ".md .pdf"),
	group(Document, ".md", ".html .pdf .docx .epub .mobi .azw3 .fb2"),
	group(Document, ".html", ".md .docx .epub .mobi .azw3 .fb2"),
	group(Document, ".docx", ".md .html .txt"),
	{Document, ebookExtensions, strings.Fields(".epub .mobi .azw3 .fb2 .pdf .html .txt .md"), true},
	group(Document, ".csv", ".xlsx"),
	group(Document, ".xlsx", ".csv"),
	group(Data, ".json", ".yaml .yml .xml .csv .xlsx"),
	group(Data, ".yaml .yml", ".json .toml"),
	group(Data, ".toml", ".yaml .yml"),
	group(Data, ".xml .csv .xlsx", ".json"),
}

func sources(f Family) []string {
	var result []string
	for _, row := range formats {
		if row.family == f {
			result = append(result, row.inputs...)
		}
	}
	return result
}

func targets(f Family, src string) []string {
	src = normalizeExt(src)
	for _, row := range formats {
		if row.family == f && slices.Contains(row.inputs, src) {
			result := slices.Clone(row.outputs)
			if row.excludeSelf {
				result = slices.DeleteFunc(result, func(out string) bool { return out == src })
			}
			return result
		}
	}
	return nil
}

func supports(f Family, src, dst string) bool {
	dst = normalizeExt(dst)
	if dst == ".jpeg" {
		dst = ".jpg"
	}
	return slices.Contains(targets(f, src), dst)
}

func Category(ext string) Family {
	ext = normalizeExt(ext)
	for _, row := range formats {
		if slices.Contains(row.inputs, ext) {
			if row.family == Data {
				return Document
			}
			return row.family
		}
	}
	return ""
}

func DefaultManager() *Manager {
	m := NewManager()
	for _, c := range []Converter{&ImageConverter{}, &VideoConverter{}, &DocumentConverter{}, &DocDataConverter{}, &AudioConverter{}} {
		if err := m.Register(c); err != nil {
			panic(err)
		}
	}
	return m
}
