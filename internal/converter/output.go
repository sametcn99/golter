package converter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// ConvertNew publishes a complete batch output only if its destination is still free.
func ConvertNew(ctx context.Context, c Converter, src, target string, opts Options) error {
	// Built-ins also expose safe direct Convert methods. Third-party adapters
	// receive only the private staging path.
	from, to := normalizeExt(filepath.Ext(src)), normalizeExt(filepath.Ext(target))
	if err := ctx.Err(); err != nil {
		return err
	}
	if opts.Profile != "" && !slices.Contains(Profiles(to), opts.Profile) {
		return fmt.Errorf("unsupported profile %s for %s", opts.Profile, to)
	}
	if opts.Profile == Custom {
		if to != ".wav" || !opts.WAV.valid() {
			return fmt.Errorf("unsupported custom WAV settings")
		}
	}
	if !c.CanConvert(from, to) {
		return fmt.Errorf("unsupported conversion: %s to %s", from, to)
	}
	if info, err := os.Stat(src); err != nil {
		return err
	} else if info.Mode().IsRegular() && info.Size() == 0 {
		return fmt.Errorf("empty input: %s", src)
	}
	write := c.Convert
	switch impl := c.(type) {
	case *ImageConverter:
		write = impl.encode
	case *DocDataConverter:
		write = impl.encode
	case *DocumentConverter:
		write = impl.encode
	case *AudioConverter:
		write = impl.encode
	case *VideoConverter:
		write = impl.encode
	}
	return stagedOutput(ctx, target, func(temp string) error {
		family := Category(filepath.Ext(src))
		if family == Audio || family == Video {
			if opts.media == nil {
				var err error
				opts.media, err = probeMedia(ctx, src)
				if err != nil {
					return err
				}
			}
			if err := opts.media.checkChannels(to); err != nil {
				return err
			}
		}
		// Decoders can translate an interrupted read into an invalid-header
		// error. Preserve the caller's cancellation before reporting codec errors.
		err := write(ctx, src, temp, opts)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		err = validateOutput(ctx, src, temp, opts)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("output validation: %w", err)
		}
		return nil
	}, publishNew)
}

func stagedOutput(ctx context.Context, target string, write func(string) error, publish func(string, string) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(target), ".golter-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	temp := filepath.Join(dir, filepath.Base(target))
	if err = write(temp); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = publish(temp, target); err != nil {
		return fmt.Errorf("cannot publish %s: %w", target, err)
	}
	return nil
}
