package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sametcn99/golter/internal/converter"
)

func reviewAgain(t *testing.T, m *Model, action string) {
	t.Helper()
	cmd := key(m, tea.KeyRunes, action)
	if cmd == nil {
		t.Fatal(m.View())
	}
	next, run := m.Update(cmd())
	*m = next.(Model)
	if m.state != StateReview || run != nil {
		t.Fatal(m.state)
	}
}

func runReview(t *testing.T, m *Model) {
	t.Helper()
	var execute func(tea.Cmd)
	execute = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for i := len(batch) - 1; i >= 0; i-- {
				execute(batch[i])
			}
			return
		}
		next, run := m.Update(msg)
		*m = next.(Model)
		execute(run)
	}
	execute(key(m, tea.KeyEnter, ""))
	if m.state != StateDone {
		t.Fatal(m.state)
	}
}

func TestRetryThenResolveAndExport(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	m := NewModel(dir)
	m.target = ".json"
	rows := make([]converter.Result, 100)
	for i := range rows {
		name := fmt.Sprintf("file%d", i)
		rows[i] = converter.Result{Source: name + ".xml", Destination: name + ".json", Status: converter.Success, Verified: true}
		if i >= 97 {
			if err := os.WriteFile(rows[i].Source, []byte("<root>ok</root>"), 0600); err != nil {
				t.Fatal(err)
			}
			rows[i].Status = converter.Failed
			rows[i].Verified = false
			rows[i].Err = errors.New("invalid XML")
		}
	}
	rows[99].Status = converter.Skipped
	rows[99].Code = "conflict"
	for _, name := range []string{"file99.json", "file99 (1).json"} {
		if err := os.WriteFile(name, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m.finish(batchResult{results: rows})
	if !strings.Contains(m.output, "97/100") || !strings.Contains(m.output, "2 failed") {
		t.Fatal(m.output)
	}
	key(&m, tea.KeyRunes, "e")
	files, _ := filepath.Glob("golter-results-*.json")
	if len(files) != 1 {
		t.Fatal(m.notice)
	}
	if !errors.Is(m.writeResults(files[0]), os.ErrExist) {
		t.Fatal("report overwritten")
	}
	data, err := os.ReadFile(files[0])
	var report []exportRow
	if err != nil || json.Unmarshal(data, &report) != nil || len(report) != 100 || report[97].Error != "invalid XML" {
		t.Fatal(err)
	}
	reviewAgain(t, &m, "R")
	if len(m.plans) != 2 {
		t.Fatal(m.plans)
	}
	key(&m, tea.KeyEsc, "")
	if m.state != StateDone || len(m.results) != 100 {
		t.Fatal(m.state)
	}
	reviewAgain(t, &m, "r")
	runReview(t, &m)
	if !strings.Contains(m.output, "99/100") || m.results[0].Engine != "" || m.results[99].Status != converter.Skipped {
		t.Fatal(m.output)
	}
	reviewAgain(t, &m, "c")
	if len(m.plans) != 1 || m.plans[0].Destination != "file99 (2).json" {
		t.Fatal(m.plans)
	}
	// An unrelated writer may win after the user reviews the proposed filename.
	if err := os.WriteFile(m.plans[0].Destination, []byte("racing"), 0600); err != nil {
		t.Fatal(err)
	}
	runReview(t, &m)
	if m.results[99].Status != converter.Skipped {
		t.Fatal(m.results[99])
	}
	reviewAgain(t, &m, "C")
	runReview(t, &m)
	if !strings.Contains(m.output, "Successfully converted 100") || m.results[99].Destination != "file99 (3).json" {
		t.Fatal(m.output)
	}
	for name, want := range map[string]string{"file99.json": "original", "file99 (1).json": "original", "file99 (2).json": "racing"} {
		if b, e := os.ReadFile(name); e != nil || string(b) != want {
			t.Fatal(name, string(b), e)
		}
	}
	if key(&m, tea.KeyRunes, "r") != nil || m.state != StateDone {
		t.Fatal("unnecessary retry")
	}
	key(&m, tea.KeyRunes, "N")
	if m.state != StateSelecting || len(m.results) != 0 || m.notice != "" {
		t.Fatal(m.state)
	}
}

func TestReplanNamesAndCancellation(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	m := NewModel(dir)
	m.target = ".json"
	conflict := converter.Result{Source: "same.xml", Destination: "same.json", Status: converter.Skipped, Code: "conflict"}
	m.finish(batchResult{results: []converter.Result{conflict, conflict, {Source: "good", Status: converter.Warning}, {Source: "cancel.wav", Status: converter.Cancelled}}})
	reviewAgain(t, &m, "c")
	if len(m.plans) != 2 || m.plans[0].Destination == m.plans[1].Destination {
		t.Fatal(m.plans)
	}
	key(&m, tea.KeyEsc, "")
	m.target = ".wav"
	m.profile = converter.Custom
	m.wav = converter.WAVSettings{Rate: 44100, Bits: 16}
	reviewAgain(t, &m, "r")
	if len(m.plans) != 1 || m.plans[0].Source != "cancel.wav" || m.plans[0].Profile != converter.Custom || m.plans[0].WAV != m.wav {
		t.Fatal(m.plans)
	}
	key(&m, tea.KeyEsc, "")
	cmd := key(&m, tea.KeyRunes, "r")
	key(&m, tea.KeyCtrlC, "")
	next, _ := m.Update(cmd())
	m = next.(Model)
	if m.state != StateDone || m.results[3].Status != converter.Cancelled || m.results[2].Status != converter.Warning {
		t.Fatal(m.results)
	}
}
