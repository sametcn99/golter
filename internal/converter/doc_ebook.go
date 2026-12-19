package converter

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	md "github.com/JohannesKaufmann/html-to-markdown"
	"golang.org/x/net/html"
	"net/url"
	"path"
	"unicode/utf8"
)

func (c *DocumentConverter) convertEbookToTextFormat(ctx context.Context, src, target string, opts Options) error {
	tempBook, cleanup, err := tempPathWithExt("golter_ebook", ".epub")
	if err != nil {
		return err
	}
	defer cleanup()

	// Calibre can insert an SVG-only titlepage into the temporary EPUB.
	// Avoid manufacturing a section with no Markdown, and ask for a
	// standard img element when the original book already has a cover.
	if strings.EqualFold(filepath.Ext(target), ".md") {
		opts.EbookArgs = append([]string{"--no-default-epub-cover", "--no-svg-cover"}, opts.EbookArgs...)
	}
	if err := c.convertEbookWithCalibre(ctx, src, tempBook, opts); err != nil {
		return err
	}

	if strings.EqualFold(filepath.Ext(target), ".html") {
		return c.convertEPUBToHTML(ctx, tempBook, target)
	}
	return c.convertEPUBToMarkdown(ctx, tempBook, target)
}

func (c *DocumentConverter) convertEbookWithCalibre(ctx context.Context, src, target string, opts Options) error {
	_, err := exec.LookPath("ebook-convert")
	if err != nil {
		return fmt.Errorf("ebook-convert not found: please install Calibre to convert ebook formats (https://calibre-ebook.com)")
	}

	args := []string{src, target}
	if len(opts.EbookArgs) > 0 {
		args = append(args, opts.EbookArgs...)
	}

	_, err = runTool(ctx, 0, "ebook-convert", args...)
	return err
}

type bookPackage struct {
	Items []struct {
		ID   string `xml:"id,attr"`
		Href string `xml:"href,attr"`
	} `xml:"manifest>item"`
	Spine []struct {
		Ref string `xml:"idref,attr"`
	} `xml:"spine>itemref"`
}

// Follow the manifest and spine in reading order. Never publish a partial book.
func walkEPUB(ctx context.Context, src string, visit func(string) error) error {
	book, e := zip.OpenReader(src)
	if e != nil {
		return e
	}
	defer book.Close()
	remaining := int64(maxDocument)
	read := func(name string) ([]byte, error) {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		f, e := book.Open(name)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(contextReader{ctx, f}, remaining+1))
		remaining -= int64(len(b))
		if remaining < 0 {
			return nil, errors.New("EPUB reading order exceeds document limit")
		}
		if !utf8.Valid(b) {
			return nil, fmt.Errorf("invalid UTF-8 in %s", name)
		}
		return b, e
	}
	var container struct {
		Files []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	b, e := read("META-INF/container.xml")
	if e != nil {
		return e
	}
	if e = xml.Unmarshal(b, &container); e != nil {
		return e
	}
	if len(container.Files) != 1 {
		return fmt.Errorf("expected one EPUB rendition, got %d", len(container.Files))
	}
	opf := container.Files[0].Path
	b, e = read(opf)
	if e != nil {
		return e
	}
	var pkg bookPackage
	if e = xml.Unmarshal(b, &pkg); e != nil {
		return e
	}
	if len(pkg.Spine) == 0 {
		return errors.New("empty EPUB spine")
	}
	entries := map[string]string{}
	for _, item := range pkg.Items {
		if _, ok := entries[item.ID]; ok || item.ID == "" {
			return fmt.Errorf("invalid manifest ID %q", item.ID)
		}
		entries[item.ID] = item.Href
	}
	for i, s := range pkg.Spine {
		name := entries[s.Ref]
		if name == "" {
			return fmt.Errorf("missing EPUB section %d (%s)", i+1, s.Ref)
		}
		u, e := url.Parse(name)
		if e != nil || u.IsAbs() || u.Host != "" {
			return fmt.Errorf("unsupported EPUB section %d (%s)", i+1, name)
		}
		b, e := read(path.Join(path.Dir(opf), u.Path))
		if e == nil {
			var body string
			body, e = bodyFragment(string(b))
			if e == nil {
				e = visit(body)
			}
		}
		if e != nil {
			return fmt.Errorf("EPUB section %d (%s): %w", i+1, name, e)
		}
	}
	return nil
}

func bodyFragment(source string) (string, error) {
	doc, e := html.Parse(strings.NewReader(source))
	if e != nil {
		return "", e
	}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.Data != "body" {
			continue
		}
		var buf bytes.Buffer
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if e := html.Render(&buf, child); e != nil {
				return "", e
			}
		}
		result := strings.TrimSpace(buf.String())
		if result == "" {
			return "", errors.New("empty body")
		}
		return result, nil
	}
	return "", errors.New("missing body")
}

func (c *DocumentConverter) convertEPUBToMarkdown(ctx context.Context, src, dst string) error {
	conv := md.NewConverter("", true, nil)
	var parts []string
	err := walkEPUB(ctx, src, func(body string) error {
		text, e := conv.ConvertString(body)
		if e != nil {
			return e
		}
		if strings.TrimSpace(text) == "" {
			return errors.New("no extractable Markdown")
		}
		parts = append(parts, text)
		return nil
	})
	if err != nil {
		return err
	}
	return os.WriteFile(dst, []byte(strings.Join(parts, "\n\n---\n\n")), 0644)
}

func (c *DocumentConverter) convertEPUBToHTML(ctx context.Context, src, dst string) error {
	var parts []string
	err := walkEPUB(ctx, src, func(body string) error { parts = append(parts, body); return nil })
	if err != nil {
		return err
	}
	return os.WriteFile(dst, []byte("<!doctype html><html><head><meta charset=\"utf-8\"></head><body>"+strings.Join(parts, "\n<hr>\n")+"</body></html>"), 0644)
}

func (c *DocumentConverter) convertEPUBToPDF(ctx context.Context, src, dst string, opts Options) error {
	if _, err := exec.LookPath("ebook-convert"); opts.engine == "ebook-convert" || opts.engine == "" && err == nil {
		if err := walkEPUB(ctx, src, func(string) error { return nil }); err != nil {
			return err
		}
		return c.convertEbookWithCalibre(ctx, src, dst, Options{})
	}
	var parts []string
	err := walkEPUB(ctx, src, func(body string) error { parts = append(parts, body); return nil })
	if err != nil {
		return err
	}
	return writeHTMLAsPDF(ctx, dst, strings.Join(parts, "<hr>"))
}
