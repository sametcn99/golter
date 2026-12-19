package converter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type tailLog []byte

func (b *tailLog) Write(p []byte) (int, error) {
	const maxLog = 16 << 10
	n := len(p)
	if n >= maxLog {
		*b = append((*b)[:0], p[n-maxLog:]...)
	} else {
		if extra := len(*b) + n - maxLog; extra > 0 {
			*b = (*b)[extra:]
		}
		*b = append(*b, p...)
	}
	return n, nil
}

type limitedOutput struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buf.Len() {
		return 0, errors.New("tool output exceeds limit")
	}
	return b.buf.Write(p)
}

func runTool(ctx context.Context, limit int, name string, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 2 * time.Second
	configureProcess(cmd)
	var log tailLog
	out := &limitedOutput{limit: limit}
	if limit > 0 {
		cmd.Stdout = out
	} else {
		cmd.Stdout = &log
	}
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%s: %w %s", name, err, strings.TrimSpace(string(log)))
	}
	return out.buf.Bytes(), nil
}
