package converter

import (
	"bytes"
	"context"
	"fmt"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/net/html"
	"os"
	"unicode"

	"path/filepath"
	"strings"

	goepub "github.com/bmaupin/go-epub"
	"github.com/go-pdf/fpdf"
	"github.com/yuin/goldmark"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gobolditalic"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/goregular"
)

func (c *DocumentConverter) convertMarkdownToHTML(ctx context.Context, src, target string) error {
	source, err := readDocument(ctx, src)
	if err != nil {
		return fmt.Errorf("failed to read markdown file: %w", err)
	}

	var buf bytes.Buffer
	if err := goldmark.Convert(source, &buf); err != nil {
		return fmt.Errorf("failed to convert markdown to HTML: %w", err)
	}

	// Wrap in basic HTML structure
	html := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>%s</title>
    <style>
        body {
            font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Oxygen, Ubuntu, sans-serif;
            line-height: 1.6;
            max-width: 800px;
            margin: 0 auto;
            padding: 20px;
            color: #333;
        }
        pre {
            background: #f4f4f4;
            padding: 15px;
            border-radius: 5px;
            overflow-x: auto;
        }
        code {
            background: #f4f4f4;
            padding: 2px 5px;
            border-radius: 3px;
        }
        img { max-width: 100%%; }
    </style>
</head>
<body>
%s
</body>
</html>`, html.EscapeString(filepath.Base(src)), buf.String())

	if err := os.WriteFile(target, []byte(html), 0644); err != nil {
		return fmt.Errorf("failed to write HTML file: %w", err)
	}

	return nil
}

func (c *DocumentConverter) convertMarkdownToPDF(ctx context.Context, src, target string, opts Options) error {
	// Keep the preflight choice stable. An engine failure must be visible.
	if opts.engine == "pandoc" {
		return c.convertWithPandoc(ctx, src, target, opts)
	}
	if opts.engine == "" {
		tools := toolsAvailable{}
		if tools.has("pandoc") && tools.has("pdflatex") {
			return c.convertWithPandoc(ctx, src, target, opts)
		}
	}
	// Fallback: goldmark → HTML → fpdf (limited tag support)
	source, err := readDocument(ctx, src)
	if err != nil {
		return fmt.Errorf("failed to read markdown file: %w", err)
	}

	var htmlBuf bytes.Buffer
	if err := goldmark.Convert(source, &htmlBuf); err != nil {
		return fmt.Errorf("failed to convert markdown: %w", err)
	}

	return writeHTMLAsPDF(ctx, target, htmlBuf.String())
}

func writeHTMLAsPDF(ctx context.Context, target, content string) error {
	pdfDoc := fpdf.New("P", "mm", "A4", "")
	pdfDoc.SetMargins(20, 20, 20)
	pdfDoc.AddPage()
	pdfDoc.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdfDoc.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdfDoc.AddUTF8FontFromBytes("Go", "I", goitalic.TTF)
	pdfDoc.AddUTF8FontFromBytes("Go", "BI", gobolditalic.TTF)
	pdfDoc.SetFont("Go", "", 12)

	_, lineHt := pdfDoc.GetFontSize()
	tree, err := html.Parse(strings.NewReader(content))
	if err != nil {
		return err
	}
	font, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		return err
	}
	var lookup sfnt.Buffer
	var render func(*html.Node, bool, bool) error
	render = func(n *html.Node, bold, italic bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if n.Type == html.TextNode {
			for _, r := range n.Data {
				if unicode.IsSpace(r) {
					continue
				}
				index, e := font.GlyphIndex(&lookup, r)
				if e != nil || index == 0 || r > 0xffff {
					return fmt.Errorf("built-in PDF font cannot render %U", r)
				}
			}
			style := ""
			if bold {
				style += "B"
			}
			if italic {
				style += "I"
			}
			pdfDoc.SetFont("Go", style, 12)
			pdfDoc.Write(lineHt, n.Data)
			return pdfDoc.Error()
		}
		block := false
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "head":
				return nil
			case "b", "strong":
				bold = true
			case "em", "i":
				italic = true
			case "br", "hr":
				pdfDoc.Ln(lineHt)
			case "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6":
				block = true
			case "img":
				return fmt.Errorf("built-in PDF cannot preserve images, use Pandoc with a PDF engine")
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if err := render(child, bold, italic); err != nil {
				return err
			}
		}
		if block {
			pdfDoc.Ln(lineHt)
		}
		return nil
	}
	if err := render(tree, false, false); err != nil {
		return err
	}

	if err := pdfDoc.OutputFileAndClose(target); err != nil {
		return fmt.Errorf("failed to create PDF: %w", err)
	}

	return nil
}

func (c *DocumentConverter) convertMarkdownToEPUB(ctx context.Context, src, target string) error {
	// Read and convert markdown to HTML
	source, err := readDocument(ctx, src)
	if err != nil {
		return fmt.Errorf("failed to read markdown file: %w", err)
	}

	var htmlBuf bytes.Buffer
	if err := goldmark.Convert(source, &htmlBuf); err != nil {
		return fmt.Errorf("failed to convert markdown: %w", err)
	}

	// Create EPUB
	title := strings.TrimSuffix(filepath.Base(src), ".md")
	e := goepub.NewEpub(title)
	e.SetAuthor("Golter Converter")

	_, err = e.AddSection(htmlBuf.String(), "Chapter 1", "", "")
	if err != nil {
		return fmt.Errorf("failed to add content to EPUB: %w", err)
	}

	if err := e.Write(target); err != nil {
		return fmt.Errorf("failed to write EPUB file: %w", err)
	}

	return nil
}

func (c *DocumentConverter) convertMarkdownToEbook(ctx context.Context, src, target string, opts Options) error {
	if strings.EqualFold(filepath.Ext(target), ".epub") {
		return c.convertMarkdownToEPUB(ctx, src, target)
	}

	tempEPUB, cleanup, err := tempPathWithExt("golter_ebook_epub", ".epub")
	if err != nil {
		return err
	}
	defer cleanup()

	if err := c.convertMarkdownToEPUB(ctx, src, tempEPUB); err != nil {
		return err
	}

	return c.convertEbookWithCalibre(ctx, tempEPUB, target, opts)
}
