package converter

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

// Element-only XML maps to objects, repeated siblings to lists, attributes
// to -name and attributed text to #text. Mixed text cannot be reordered.
func readXML(ctx context.Context, b []byte) (any, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	var parse func(int) (map[string]any, string, error)
	parse = func(depth int) (map[string]any, string, error) {
		if depth > maxDepth {
			return nil, "", errors.New("XML nesting limit exceeded")
		}
		out := map[string]any{}
		var content strings.Builder
		last := ""
		for {
			if e := ctx.Err(); e != nil {
				return nil, "", e
			}
			tok, err := d.Token()
			if err == io.EOF && depth == 0 {
				break
			}
			if err != nil {
				return nil, "", err
			}
			switch x := tok.(type) {
			case xml.CharData:
				content.Write(x)
			case xml.Directive:
				return nil, "", errors.New("XML directives are unsupported")
			case xml.EndElement:
				return out, content.String(), nil
			case xml.StartElement:
				if depth == 0 && len(out) > 0 {
					return nil, "", errors.New("multiple XML roots")
				}
				if x.Name.Space != "" {
					return nil, "", errors.New("XML namespaces are unsupported")
				}
				name := x.Name.Local
				obj, text, e := parse(depth + 1)
				if e != nil {
					return nil, "", e
				}
				if len(obj) > 0 && strings.TrimSpace(text) != "" {
					return nil, "", fmt.Errorf("mixed text and elements in <%s>", name)
				}
				for _, attr := range x.Attr {
					k := "-" + attr.Name.Local
					if attr.Name.Space != "" || attr.Name.Local == "xmlns" {
						return nil, "", errors.New("namespace attribute unsupported")
					}
					if _, exists := obj[k]; exists {
						return nil, "", fmt.Errorf("duplicate attribute %s", k)
					}
					obj[k] = attr.Value
				}
				var value any = obj
				if len(obj) == 0 {
					value = text
				} else if len(obj) == len(x.Attr) && text != "" {
					obj["#text"] = text
				}
				if old, ok := out[name]; ok {
					if last != name {
						return nil, "", fmt.Errorf("interleaved <%s> elements would change order", name)
					}
					list, ok := old.([]any)
					if !ok {
						list = []any{old}
					}
					value = append(list, value)
				}
				last = name
				out[name] = value
			}
		}
		if len(out) != 1 || strings.TrimSpace(content.String()) != "" {
			return nil, "", errors.New("expected one XML root and no trailing text")
		}
		return out, "", nil
	}
	v, _, err := parse(0)
	return v, err
}

var elementName = regexp.MustCompile(`^[\pL_][\pL\pN\pM_.-]*$`)

func writeXML(value any) ([]byte, error) {
	var out bytes.Buffer
	e := xml.NewEncoder(&out)
	e.Indent("", "  ")
	var emit func(string, any, string) error
	emit = func(name string, v any, path string) error {
		if !elementName.MatchString(name) {
			return fmt.Errorf("invalid XML name %q at %s", name, path)
		}
		if v == nil {
			return fmt.Errorf("null cannot be represented at %s", path)
		}
		if items, ok := v.([]any); ok {
			if len(items) == 0 {
				return fmt.Errorf("empty array at %s", path)
			}
			for i, item := range items {
				if _, ok := item.([]any); ok {
					return fmt.Errorf("nested array at %s", path)
				}
				if err := emit(name, item, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
			return nil
		}
		start := xml.StartElement{Name: xml.Name{Local: name}}
		attrs, children := []string{}, []string{}
		obj, isObject := v.(map[string]any)
		for key := range obj {
			if strings.HasPrefix(key, "-") {
				attrs = append(attrs, key)
			} else {
				children = append(children, key)
			}
		}
		sort.Strings(attrs)
		sort.Strings(children)
		for _, key := range attrs {
			s, ok := obj[key].(string)
			if !ok || !elementName.MatchString(key[1:]) || key == "-xmlns" || !validXMLString(s) {
				return fmt.Errorf("invalid XML attribute %s.%s", path, key)
			}
			start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: key[1:]}, Value: s})
		}
		if err := e.EncodeToken(start); err != nil {
			return err
		}
		if isObject && len(children) == 1 && children[0] == "#text" {
			text, ok := obj["#text"].(string)
			if !ok {
				return fmt.Errorf("invalid #text at %s", path)
			}
			v = text
			isObject = false
		}
		if isObject {
			if len(obj) == 0 {
				return fmt.Errorf("empty object at %s", path)
			}
			for _, key := range children {
				if err := emit(key, obj[key], path+"."+key); err != nil {
					return err
				}
			}
		} else {
			text := fmt.Sprint(v)
			if !validXMLString(text) {
				return fmt.Errorf("invalid XML character at %s", path)
			}
			if err := e.EncodeToken(xml.CharData(text)); err != nil {
				return err
			}
		}
		return e.EncodeToken(start.End())
	}
	root := "doc"
	switch x := value.(type) {
	case map[string]any:
		if len(x) == 1 {
			for key, child := range x {
				if _, list := child.([]any); !list {
					root = key
					value = child
				}
			}
		}
	case []any:
		value = map[string]any{"root": x}
	default:
		root = "root"
	}
	if err := emit(root, value, "$."+root); err != nil {
		return nil, err
	}
	if err := e.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func validXMLString(s string) bool {
	for _, r := range s {
		if (r < 32 && r != '\n' && r != '\t' && r != '\r') || r == 0xfffe || r == 0xffff {
			return false
		}
	}
	return true
}
