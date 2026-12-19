package converter

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pelletier/go-toml/v2"
	"github.com/xuri/excelize/v2"
)

func validateOutput(ctx context.Context, src, path string, opts Options) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("empty or non-regular output")
	}
	ext := normalizeExt(filepath.Ext(path))
	if Category(ext) == Audio || Category(ext) == Video {
		return validateMedia(ctx, opts, path)
	}
	switch ext {
	case ".csv":
		return scanCSV(ctx, path, func([]string) error { return nil })
	case ".xlsx":
		f, e := excelize.OpenFile(path)
		if e != nil {
			return e
		}
		n := 0
		e = scanSheet(ctx, f, "Sheet1", func([]string) error { n++; return nil })
		e = errors.Join(e, f.Close())
		if e != nil {
			return e
		}
		if n == 0 {
			return errors.New("empty sheet")
		}
		return nil
	case ".json":
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		d := json.NewDecoder(contextReader{ctx, f})
		d.UseNumber()
		// Consume one complete value without buffering an exported table.
		depth := 0
		for {
			tok, e := d.Token()
			if e != nil {
				return e
			}
			switch tok {
			case json.Delim('['), json.Delim('{'):
				depth++
			case json.Delim(']'), json.Delim('}'):
				depth--
			}
			if depth == 0 {
				break
			}
		}
		if _, err = d.Token(); err != io.EOF {
			return errors.New("trailing JSON")
		}
		return nil
	case ".xml", ".yaml", ".yml", ".toml":
		b, err := readDocument(ctx, path)
		if err != nil {
			return err
		}
		switch ext {
		case ".xml":
			_, err = readXML(ctx, b)
		case ".toml":
			err = toml.Unmarshal(b, new(map[string]any))
		default:
			_, err = readYAML(b, false)
		}
		return err
	case ".png", ".jpg", ".jpeg", ".webp":
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		cfg, format, e := image.DecodeConfig(bufio.NewReader(f))
		if e != nil {
			return e
		}
		if ext == ".jpg" {
			ext = ".jpeg"
		}
		if "."+format != ext || cfg.Width < 1 || cfg.Height < 1 {
			return fmt.Errorf("invalid %s header", ext)
		}
		if fi, e := os.Stat(src); e != nil {
			return e
		} else if fi.Mode().IsRegular() {
			original, e := os.Open(src)
			if e != nil {
				return e
			}
			defer original.Close()
			before, originalFormat, e := image.DecodeConfig(original)
			if e != nil {
				return e
			}
			meta, e := inspectImage(ctx, original, originalFormat)
			if e != nil {
				return e
			}
			if meta.orientation >= 5 {
				before.Width, before.Height = before.Height, before.Width
			}
			if meta.profile != nil {
				after, e := inspectImage(ctx, f, format)
				if e != nil {
					return e
				}
				if !bytes.Equal(meta.profile, after.profile) {
					return errors.New("ICC profile changed")
				}
			}
			if before.Width != cfg.Width || before.Height != cfg.Height {
				return errors.New("image dimensions changed")
			}
		}
		return nil
	case ".pdf":
		n, err := api.PageCountFile(path)
		if err != nil {
			return err
		}
		if n < 1 {
			return errors.New("empty PDF")
		}
		if normalizeExt(filepath.Ext(src)) == ".pdf" {
			before, e := api.PageCountFile(src)
			if e != nil {
				return e
			}
			if before != n {
				return fmt.Errorf("PDF page count changed from %d to %d", before, n)
			}
		}
		return nil
	case ".epub":
		return walkEPUB(ctx, path, func(string) error { return nil })
	case ".docx":
		z, e := zip.OpenReader(path)
		if e != nil {
			return e
		}
		defer z.Close()
		entry, e := z.Open("word/document.xml")
		if e != nil {
			return e
		}
		defer entry.Close()
		return checkXMLContainer(ctx, entry, "document")
	case ".fb2":
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		return checkXMLContainer(ctx, f, "FictionBook")
	case ".mobi", ".azw3":
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		var magic [8]byte
		if _, e = f.ReadAt(magic[:], 60); e != nil {
			return e
		}
		if string(magic[:]) != "BOOKMOBI" {
			return errors.New("invalid Kindle container")
		}
		return nil
	case ".txt", ".md", ".html":
		b, e := readDocument(ctx, path)
		if e != nil {
			return e
		}
		if !utf8.Valid(b) || len(bytes.TrimSpace(b)) == 0 || bytes.IndexByte(b, 0) >= 0 {
			return errors.New("invalid text output")
		}
		if ext == ".html" && !strings.Contains(string(b), "<") {
			return errors.New("missing HTML markup")
		}
		return nil
	}
	return fmt.Errorf("missing validator for %s", ext)
}

func checkXMLContainer(ctx context.Context, in io.Reader, root string) error {
	decoder := xml.NewDecoder(contextReader{ctx, in})
	depth := 0
	seen := false
	for {
		tok, err := decoder.Token()
		if err == io.EOF && seen && depth == 0 {
			return nil
		}
		if err != nil {
			return err
		}
		switch value := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				if seen || value.Name.Local != root {
					return fmt.Errorf("expected single <%s> root", root)
				}
				seen = true
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(value)) > 0 {
				return errors.New("unexpected XML text outside root")
			}
		}
	}
}
