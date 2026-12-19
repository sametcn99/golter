package converter

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func FuzzXML(f *testing.F) {
	for _, s := range []string{"<a>A &amp; B</a>", "<x/> <y/>", "<p>before<b/>after</p>", "<x><name>İzmir</name></x>"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 32768 {
			return
		}
		tree, err := readXML(t.Context(), b)
		if err != nil {
			return
		}
		if _, err = json.Marshal(tree); err != nil {
			t.Fatal(err)
		}
		out, err := writeXML(tree)
		if err != nil {
			return
		}
		if err = xml.Unmarshal(out, new(struct{})); err != nil {
			t.Fatal(err)
		}
	})
}

func FuzzTable(f *testing.F) {
	for _, v := range []string{"", ",", "a\nb", "  Ada", "ö", "\"quote\"", "\xef\xbb\xbfvalue"} {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, v string) {
		if len(v) > 16384 || !utf8.ValidString(v) || strings.Contains(v, "\r") {
			return
		}
		dir := t.TempDir()
		file := filepath.Join(dir, "value.csv")
		b, err := json.Marshal([]map[string]string{{"v": v}})
		if err != nil {
			t.Fatal(err)
		}
		src := filepath.Join(dir, "input.json")
		put(t, src, string(b))
		if err := streamJSONTable(t.Context(), src, file); err != nil {
			t.Fatal(err)
		}
		var records []string
		if err := scanCSV(t.Context(), file, func(r []string) error { records = append(records, r...); return nil }); err != nil || len(records) != 2 || records[1] != v {
			t.Fatal(records, err)
		}
	})
}

func FuzzEPUB(f *testing.F) {
	f.Add([]byte("<html><body><p>İstanbul Son</p></body></html>"))
	f.Add([]byte("PK\x03\x04"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 32768 {
			return
		}
		if bytes.HasPrefix(b, []byte("PK")) {
			p := filepath.Join(t.TempDir(), "file.epub")
			if err := os.WriteFile(p, b, 0600); err != nil {
				t.Fatal(err)
			}
			_ = walkEPUB(context.Background(), p, func(string) error { return nil })
		} else if utf8.Valid(b) {
			_, _ = bodyFragment(string(b))
		}
	})
}
