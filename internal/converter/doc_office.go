package converter

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

func (c *DocumentConverter) convertWithPandoc(ctx context.Context, src, target string, opts Options) error {
	_, err := exec.LookPath("pandoc")
	if err != nil {
		return fmt.Errorf("pandoc not found: please install Pandoc to convert DOCX formats (https://pandoc.org)")
	}

	args := []string{src, "-o", target}
	if strings.EqualFold(filepath.Ext(target), ".txt") {
		args = append(args, "-t", "plain")
	}
	if len(opts.PandocArgs) > 0 {
		args = append(args, opts.PandocArgs...)
	}

	_, err = runTool(ctx, 0, "pandoc", args...)
	return err
}
