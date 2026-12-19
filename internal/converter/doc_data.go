package converter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"
)

// DocDataConverter handles structured data format conversions.
type DocDataConverter struct{}

func (c *DocDataConverter) Name() string {
	return "Doc Data Converter"
}

func (c *DocDataConverter) SupportedSourceExtensions() []string        { return sources(Data) }
func (c *DocDataConverter) SupportedTargetFormats(src string) []string { return targets(Data, src) }
func (c *DocDataConverter) CanConvert(src, dst string) bool            { return supports(Data, src, dst) }
func (c *DocDataConverter) Convert(ctx context.Context, src, target string, opts Options) error {
	return ConvertNew(ctx, c, src, target, opts)
}

func yamlNumbers(value any) any {
	switch v := value.(type) {
	case json.Number:
		tag := "!!int"
		if strings.ContainsAny(string(v), ".eE") {
			tag = "!!float"
		}
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: string(v)}
	case []any:
		for i, child := range v {
			v[i] = yamlNumbers(child)
		}
	case map[string]any:
		for key, child := range v {
			v[key] = yamlNumbers(child)
		}
	}
	return value
}

func normalizeHeaders(headers []string) ([]string, error) {
	seen := make(map[string]bool, len(headers))
	normalized := make([]string, len(headers))
	for i, header := range headers {
		if strings.TrimSpace(header) == "" {
			normalized[i] = fmt.Sprintf("col%d", i+1)
		} else {
			normalized[i] = header
		}
		if seen[normalized[i]] {
			return nil, fmt.Errorf("duplicate column name %q at column %d", normalized[i], i+1)
		}
		seen[normalized[i]] = true
	}
	return normalized, nil
}

// Tree conversions are bounded. Tables use streaming readers instead.
const maxDocument = 64 << 20
const maxDepth = 128

func readDocument(ctx context.Context, path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil {
		return nil, err
	} else if st.Mode().IsRegular() && st.Size() > maxDocument {
		return nil, fmt.Errorf("%s exceeds %d MiB document limit", filepath.Base(path), maxDocument>>20)
	}
	b, err := io.ReadAll(io.LimitReader(contextReader{ctx, f}, maxDocument+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxDocument {
		return nil, fmt.Errorf("%s exceeds %d MiB document limit", filepath.Base(path), maxDocument>>20)
	}
	if !utf8.Valid(b) {
		return nil, errors.New("input must be UTF-8")
	}
	return bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(b)
}

func (c *DocDataConverter) encode(ctx context.Context, src, target string, opts Options) error {
	from, to := normalizeExt(filepath.Ext(src)), normalizeExt(filepath.Ext(target))
	if !c.CanConvert(from, to) {
		return fmt.Errorf("unsupported conversion: %s to %s", from, to)
	}
	if from == ".csv" || from == ".xlsx" {
		return convertTable(ctx, src, target)
	}
	if from == ".json" && (to == ".csv" || to == ".xlsx") {
		return streamJSONTable(ctx, src, target)
	}
	b, err := readDocument(ctx, src)
	if err != nil {
		return err
	}
	var value any
	switch from {
	case ".json":
		value, err = readJSON(ctx, b)
	case ".yaml", ".yml":
		value, err = readYAML(b, to == ".toml")
	case ".toml":
		var v map[string]any
		err = toml.Unmarshal(b, &v)
		value = v
	case ".xml":
		value, err = readXML(ctx, b)
	}
	if err != nil {
		return fmt.Errorf("parse %s: %w", from, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var out []byte
	switch to {
	case ".yaml", ".yml":
		out, err = yaml.Marshal(yamlNumbers(value))
	case ".json":
		out, err = json.MarshalIndent(value, "", "  ")
	case ".toml":
		out, err = toml.Marshal(value)
	case ".xml":
		out, err = writeXML(value)
	default:
		return fmt.Errorf("unsupported conversion to %s", to)
	}
	if err != nil {
		return fmt.Errorf("encode %s: %w", to, err)
	}
	return os.WriteFile(target, out, 0644)
}

// Use tokens so that duplicate keys cannot be overwritten before validation.
func readJSON(ctx context.Context, b []byte) (any, error) {
	if !utf8.Valid(b) {
		return nil, errors.New("invalid UTF-8")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var visit func(int) (any, error)
	visit = func(depth int) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if depth > maxDepth {
			return nil, errors.New("JSON nesting limit exceeded")
		}
		tok, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch tok {
		case json.Delim('{'):
			obj := map[string]any{}
			for d.More() {
				k, e := d.Token()
				if e != nil {
					return nil, e
				}
				key, ok := k.(string)
				if !ok {
					return nil, errors.New("expected JSON key")
				}
				if _, found := obj[key]; found {
					return nil, fmt.Errorf("duplicate key %q at byte %d", key, d.InputOffset())
				}
				obj[key], e = visit(depth + 1)
				if e != nil {
					return nil, fmt.Errorf("%s: %w", key, e)
				}
			}
			_, err = d.Token()
			return obj, err
		case json.Delim('['):
			arr := make([]any, 0)
			for d.More() {
				v, e := visit(depth + 1)
				if e != nil {
					return nil, fmt.Errorf("[%d]: %w", len(arr), e)
				}
				arr = append(arr, v)
			}
			_, err = d.Token()
			return arr, err
		default:
			return tok, nil
		}
	}
	value, err := visit(0)
	if err != nil {
		return nil, err
	}
	if _, err = d.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing JSON near byte %d", d.InputOffset())
	}
	return value, nil
}

func readYAML(b []byte, asTOML bool) (any, error) {
	d := yaml.NewDecoder(bytes.NewReader(b))
	var root yaml.Node
	if e := d.Decode(&root); e != nil {
		return nil, e
	}
	if e := d.Decode(new(yaml.Node)); e != io.EOF {
		return nil, errors.New("expected one YAML document, found trailing data")
	}
	if len(root.Content) != 1 {
		return nil, errors.New("empty YAML document")
	}
	return yamlValue(root.Content[0], asTOML, 0)
}

func yamlValue(n *yaml.Node, asTOML bool, depth int) (any, error) {
	invalid := func(what string) (any, error) {
		return nil, fmt.Errorf("YAML line %d column %d: %s", n.Line, n.Column, what)
	}
	if depth > maxDepth {
		return invalid("nesting limit exceeded")
	}
	switch n.Kind {
	case yaml.MappingNode:
		if n.ShortTag() != "!!map" {
			return invalid("unsupported mapping tag")
		}
		v := map[string]any{}
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.ShortTag() != "!!str" {
				return invalid("only string keys are supported")
			}
			if _, ok := v[key.Value]; ok {
				return invalid("duplicate key " + key.Value)
			}
			item, err := yamlValue(n.Content[i+1], asTOML, depth+1)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key.Value, err)
			}
			v[key.Value] = item
		}
		return v, nil
	case yaml.SequenceNode:
		if n.ShortTag() != "!!seq" {
			return invalid("unsupported sequence tag")
		}
		a := make([]any, len(n.Content))
		for i, node := range n.Content {
			v, err := yamlValue(node, asTOML, depth+1)
			if err != nil {
				return nil, err
			}
			a[i] = v
		}
		return a, nil
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!timestamp", "!!str":
			return n.Value, nil
		case "!!null":
			if asTOML {
				return invalid("null cannot be represented in TOML")
			}
			return nil, nil
		case "!!bool":
			var v bool
			err := n.Decode(&v)
			return v, err
		case "!!int", "!!float":
			num := json.Number(n.Value)
			if n.Value == "" {
				return invalid("empty number")
			}
			if _, err := json.Marshal(num); err != nil {
				return invalid("use decimal JSON-compatible numbers")
			}
			if !asTOML {
				return num, nil
			}
			if n.ShortTag() == "!!int" {
				v, e := num.Int64()
				return v, e
			}
			v, e := num.Float64()
			return v, e
		}
	}
	return invalid("unsupported alias, merge or tag")
}
