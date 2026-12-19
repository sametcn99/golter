package converter

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// DocumentConverter handles document format conversions
type DocumentConverter struct{}

var ebookExtensions = []string{
	".epub",
	".mobi",
	".azw",
	".azw3",
	".fb2",
}

func isEbookExt(ext string) bool {
	ext = normalizeExt(ext)
	return slices.Contains(ebookExtensions, ext)
}

func tempPathWithExt(prefix, ext string) (string, func(), error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", nil, fmt.Errorf("failed to create temp dir: %w", err)
	}
	cleanup := func() {
		_ = os.RemoveAll(dir)
	}
	return filepath.Join(dir, "temp"+ext), cleanup, nil
}

func (c *DocumentConverter) Name() string {
	return "Document Converter"
}

func (c *DocumentConverter) SupportedSourceExtensions() []string { return sources(Document) }
func (c *DocumentConverter) SupportedTargetFormats(src string) []string {
	return targets(Document, src)
}

func (c *DocumentConverter) CanConvert(src, dst string) bool { return supports(Document, src, dst) }
func (c *DocumentConverter) Convert(ctx context.Context, src, target string, opts Options) error {
	return ConvertNew(ctx, c, src, target, opts)
}

func (c *DocumentConverter) encode(ctx context.Context, src, target string, opts Options) error {
	srcExt := normalizeExt(filepath.Ext(src))
	targetExt := normalizeExt(filepath.Ext(target))

	if !c.CanConvert(srcExt, targetExt) {
		return fmt.Errorf("unsupported conversion: %s to %s", srcExt, targetExt)
	}
	// Validate source file exists
	if _, err := os.Stat(src); errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("source file not found: %s", src)
	}

	switch srcExt {
	case ".pdf":
		if targetExt == ".md" {
			return c.convertPDFToMarkdown(ctx, src, target, opts)
		} else if targetExt == ".pdf" {
			return c.compressPDF(ctx, src, target)
		}
	case ".md":
		if targetExt == ".html" {
			return c.convertMarkdownToHTML(ctx, src, target)
		} else if targetExt == ".pdf" {
			return c.convertMarkdownToPDF(ctx, src, target, opts)
		} else if targetExt == ".docx" {
			return c.convertWithPandoc(ctx, src, target, opts)
		} else if targetExt == ".epub" {
			return c.convertMarkdownToEPUB(ctx, src, target)
		} else if isEbookExt(targetExt) {
			return c.convertMarkdownToEbook(ctx, src, target, opts)
		}
	case ".html":
		if targetExt == ".md" {
			return c.convertHTMLToMarkdown(ctx, src, target)
		} else if targetExt == ".docx" {
			return c.convertWithPandoc(ctx, src, target, opts)
		} else if targetExt == ".epub" {
			return c.convertHTMLToEPUB(ctx, src, target)
		} else if isEbookExt(targetExt) {
			return c.convertHTMLToEbook(ctx, src, target, opts)
		}
	case ".docx":
		return c.convertWithPandoc(ctx, src, target, opts)
	case ".csv", ".xlsx":
		return convertTable(ctx, src, target)
	case ".epub":
		switch targetExt {
		case ".md":
			return c.convertEPUBToMarkdown(ctx, src, target)
		case ".html":
			return c.convertEPUBToHTML(ctx, src, target)
		case ".pdf":
			return c.convertEPUBToPDF(ctx, src, target, opts)
		default:
			if err := walkEPUB(ctx, src, func(string) error { return nil }); err != nil {
				return err
			}
			return c.convertEbookWithCalibre(ctx, src, target, opts)
		}
	case ".mobi", ".azw", ".azw3", ".fb2":
		if targetExt == ".md" || targetExt == ".html" {
			return c.convertEbookToTextFormat(ctx, src, target, opts)
		}
		return c.convertEbookWithCalibre(ctx, src, target, opts)
	}
	return fmt.Errorf("unsupported conversion: %s to %s", srcExt, targetExt)
}
