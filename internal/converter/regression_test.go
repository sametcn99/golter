package converter

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readText(t *testing.T, p string) string {
	t.Helper()
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}

func TestRejectAmbiguousInputs(t *testing.T) {
	for _, tc := range []struct{ name, ext, to, input string }{
		{"bad name", "json", "xml", `{"bad key":"a"}`},
		{"duplicate", "json", "yaml", `{"a":{"n":1,"n":2}}`},
		{"two roots", "xml", "json", "<p>first</p><p>second</p>"},
		{"mixed", "xml", "json", "<p>Hi <b>world</b> !!!</p>"},
		{"empty", "json", "csv", "[]"},
		{"missing", "json", "xlsx", `[{"v":"a"},{}]`},
		{"null", "json", "csv", `[{"v":null},{"v":""},{}]`},
		{"multi yaml", "yaml", "json", "id: 1\n---\nid: 2\n"},
		{"multi toml", "yaml", "toml", "id: 1\n---\nid: 2\n"},
		{"null toml", "yaml", "toml", "a: 1\nb: null\n"},
		{"too long", "csv", "xlsx", "id\n" + strings.Repeat("A", 32767) + "END\n"},
		{"unclosed", "csv", "json", "id\n\"test\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			s := filepath.Join(dir, "input."+tc.ext)
			d := filepath.Join(dir, "out."+tc.to)
			put(t, s, tc.input)
			var c Converter = &DocDataConverter{}
			if tc.ext == "csv" && tc.to == "xlsx" {
				c = &DocumentConverter{}
			}
			if e := ConvertNew(t.Context(), c, s, d, Options{}); e == nil {
				t.Error("accepted ambiguous input")
			}
			if _, e := os.Stat(d); !errors.Is(e, os.ErrNotExist) {
				t.Error("output published")
			}
			if readText(t, s) != tc.input {
				t.Fatal("source changed")
			}
		})
	}
}

func TestFaithfulConversions(t *testing.T) {
	c := &DocDataConverter{}
	o := &DocumentConverter{}
	d := t.TempDir()
	step := func(t *testing.T, conv Converter, src, name string) string {
		t.Helper()
		dst := filepath.Join(d, name)
		if err := ConvertNew(t.Context(), conv, src, dst, Options{}); err != nil {
			t.Fatal(err)
		}
		return dst
	}
	t.Run("escape", func(t *testing.T) {
		s := filepath.Join(d, "a.json")
		put(t, s, `{"root":{"title":"A & B < C"}}`)
		var out struct {
			Title string `xml:"title"`
		}
		if err := xml.Unmarshal([]byte(readText(t, step(t, c, s, "out.xml"))), &out); err != nil || out.Title != "A & B < C" {
			t.Fatal(out, err)
		}
	})
	t.Run("spreadsheet", func(t *testing.T) {
		s := filepath.Join(d, "b.csv")
		put(t, s, "\ufeffid,\n1,  IMPORTANT\n2,\n")
		x := step(t, o, s, "b.xlsx")
		var rows []map[string]string
		if e := json.Unmarshal([]byte(readText(t, step(t, c, x, "b.json"))), &rows); e != nil || len(rows) != 2 || rows[0]["id"] != "1" || rows[0]["col2"] != "  IMPORTANT" {
			t.Error(rows, e)
		}
		step(t, c, step(t, o, x, "back.csv"), "back.json")
	})
	t.Run("single empty", func(t *testing.T) {
		s := filepath.Join(d, "empty.json")
		put(t, s, `[{"v":""},{"v":""}]`)
		for _, ext := range []string{"csv", "xlsx"} {
			dest := step(t, c, step(t, c, s, "blank."+ext), "back-"+ext+".json")
			var rows []map[string]string
			if err := json.Unmarshal([]byte(readText(t, dest)), &rows); err != nil || len(rows) != 2 {
				t.Error(rows, err)
			}
		}
	})
	t.Run("yaml", func(t *testing.T) {
		s := filepath.Join(d, "num.json")
		const n = "123456789012345678901234567890"
		put(t, s, `{"id":`+n+`,"dec":0.1234567890123456789}`)
		out := step(t, c, step(t, c, s, "num.yaml"), "num2.json")
		assertText(t, out, n)
		assertText(t, out, "0.1234567890123456789")
	})
}

func TestInvalidEngineOutput(t *testing.T) {
	for _, body := range []string{"", "{", "null{}"} {
		dir := t.TempDir()
		dst := filepath.Join(dir, "out.json")
		c := &MockConverter{supportedTargets: map[string][]string{".xml": {".json"}}, convertFunc: func(_ context.Context, _, dst string, _ Options) error { return os.WriteFile(dst, []byte(body), 0600) }}
		src := filepath.Join(dir, "in.xml")
		put(t, src, "<a/>")
		if e := ConvertNew(t.Context(), c, src, dst, Options{}); e == nil {
			t.Errorf("published %q", body)
		}
		if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("invalid output visible")
		}
	}
}

func TestExcelLimitsAndTypes(t *testing.T) {
	for _, n := range []int{32766, 32767, 32768} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			dir := t.TempDir()
			s := filepath.Join(dir, "long.csv")
			dst := filepath.Join(dir, "long.xlsx")
			original := "value\n" + strings.Repeat("ş", n) + "\n"
			put(t, s, original)
			c := &DocumentConverter{}
			err := c.Convert(t.Context(), s, dst, Options{})
			if n > 32767 {
				if err == nil {
					t.Fatal("truncation")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			back := filepath.Join(dir, "back.csv")
			if err = c.Convert(t.Context(), dst, back, Options{}); err != nil || readText(t, back) != original {
				t.Fatal("cell changed", err)
			}
		})
	}
	dir := t.TempDir()
	s := filepath.Join(dir, "table.csv")
	put(t, s, "id,name,note\r\n001,  İstanbul,\"one\r\ntwo\"\r\n")
	dst := filepath.Join(dir, "out.json")
	if err := (&DocDataConverter{}).Convert(t.Context(), s, dst, Options{}); err != nil {
		t.Fatal(err)
	}
	var rows []map[string]string
	if e := json.Unmarshal([]byte(readText(t, dst)), &rows); e != nil || len(rows) != 1 || rows[0]["id"] != "001" || rows[0]["name"] != "  İstanbul" || rows[0]["note"] != "one\ntwo" {
		t.Fatal(rows, e)
	}
}

func TestBoundedRunner(t *testing.T) {
	var b tailLog
	for i := 0; i < 1000; i++ {
		_, _ = b.Write([]byte(strings.Repeat("a", 150)))
	}
	_, _ = b.Write([]byte("last"))
	if len(b) != 16384 || !strings.HasSuffix(string(b), "last") {
		t.Fatal(len(b))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := runTool(ctx, 100, "missing-tool"); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

func TestStreamingQueue(t *testing.T) {
	for _, n := range []int{1, 4, 20} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			dir := t.TempDir()
			var files []string
			for i := 0; i < n; i++ {
				src := filepath.Join(dir, fmt.Sprintf("part-%d.csv", i))
				put(t, src, "id,city\n"+strings.Repeat("001,İstanbul\n", 1000))
				files = append(files, src)
			}
			plans := DefaultManager().PlanBatch(t.Context(), files, ".json", "")
			if BatchSlots(plans) != 1 {
				t.Fatal("table work must be serialized")
			}
			started := time.Now()
			for _, p := range plans {
				r := p.Execute(t.Context())
				if r.Err != nil || !r.Verified {
					t.Fatal(r)
				}
				if strings.Count(readText(t, r.Destination), "İstanbul") != 1000 {
					t.Fatal("row count mismatch")
				}
			}
			t.Logf("files=%d workers=1 rows=%d elapsed=%s", n, n*1000, time.Since(started))
		})
	}
}

func TestCancelTool(t *testing.T) {
	if os.Getenv("GOLTER_TEST_HELPER") == "sleep" {
		time.Sleep(10 * time.Second)
		return
	}
	t.Setenv("GOLTER_TEST_HELPER", "sleep")
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := runTool(ctx, 0, os.Args[0], "-test.run=^TestCancelTool$")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second {
		t.Fatal(err)
	}
}

func TestStrictStreamingTable(t *testing.T) {
	for _, tc := range []string{
		`[{"a":1},{"a":2,"a":3}]`, `[{"a":1}] []`, `[{"a":1},]`, `[{"a":1}`, `[1,2,{"b":3}]`,
		"[{\"a\":1},{\"a\":\"\xff\"}]", `{"a":1}{"b":2}`, `[{"a":[{"x":1,"x":2}]}]`,
	} {
		for _, ext := range []string{".csv", ".xlsx"} {
			src := filepath.Join(t.TempDir(), "bad.json")
			put(t, src, tc)
			r := DefaultManager().PlanBatch(t.Context(), []string{src}, ext, "")[0].Execute(t.Context())
			if r.Err == nil {
				t.Fatalf("%s accepted %q", ext, tc)
			}
			if _, e := os.Stat(r.Destination); !os.IsNotExist(e) {
				t.Fatal("partial table published")
			}
		}
	}
	src := filepath.Join(t.TempDir(), "good.json")
	put(t, src, "\xef\xbb\xbf \t\n"+`[{"id":12345678901234567890,"name":"Çağrı"}]`)
	out := convertChecked(t, src, ".csv")
	if readText(t, out) != "id,name\n12345678901234567890,Çağrı\n" {
		t.Fatal(readText(t, out))
	}
}
