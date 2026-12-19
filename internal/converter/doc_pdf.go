package converter

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/ledongthuc/pdf"
	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

func (c *DocumentConverter) convertPDFToMarkdown(ctx context.Context, src, target string, opts Options) error {
	var content string
	if _, e := exec.LookPath("pdftotext"); opts.engine == "pdftotext" || opts.engine == "" && e == nil {
		b, err := runTool(ctx, maxDocument, "pdftotext", "-enc", "UTF-8", "-nopgbrk", src, "-")
		if err != nil {
			return err
		}
		content = string(b)
	} else {
		f, r, err := pdf.Open(src)
		if err != nil {
			return fmt.Errorf("open PDF: %w", err)
		}
		defer f.Close()
		var text strings.Builder
		for i := 1; i <= r.NumPage(); i++ {
			if e := ctx.Err(); e != nil {
				return e
			}
			page := r.Page(i)
			for _, name := range page.Fonts() {
				if page.Font(name).V.Key("Subtype").Name() == "Type0" {
					return fmt.Errorf("page %d needs Poppler pdftotext for Unicode fonts", i)
				}
			}
			s, err := page.GetPlainText(nil)
			if err != nil {
				return err
			}
			if len(s)+text.Len() > maxDocument {
				return fmt.Errorf("extracted PDF text exceeds limit")
			}
			text.WriteString(s)
			text.WriteByte(10)
		}
		content = text.String()
	}
	if strings.TrimSpace(content) == "" {
		return fmt.Errorf("no PDF text found, scanned files require OCR")
	}
	if strings.ContainsFunc(content, func(r rune) bool { return r == unicode.ReplacementChar || unicode.IsControl(r) && !unicode.IsSpace(r) }) {
		return fmt.Errorf("unreliable PDF character mapping")
	}
	// Basic markdown formatting
	content = "# " + filepath.Base(src) + "\n\n" + content

	if err := os.WriteFile(target, []byte(content), 0644); err != nil {
		return fmt.Errorf("failed to write markdown file: %w", err)
	}

	return nil
}

func (c *DocumentConverter) compressPDF(ctx context.Context, src, target string) error {
	conf := model.NewDefaultConfiguration()
	conf.Cmd = model.OPTIMIZE

	if err := api.OptimizeFile(src, target, conf); err != nil {
		return fmt.Errorf("failed to compress PDF: %w", err)
	}

	return nil
}
