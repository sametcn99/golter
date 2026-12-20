package tui

import (
	"encoding/json"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sametcn99/golter/internal/converter"
)

// Plans for a retry are dense. Keep original row numbers for cumulative results,
// including duplicate source names and out-of-order worker completions.
func (m Model) resultIndex(i int) int {
	if len(m.retryIndices) > 0 {
		return m.retryIndices[i]
	}
	return i
}

func (m Model) retry(conflicts bool) (tea.Model, tea.Cmd) {
	var previous []converter.Result
	for i, r := range m.results {
		eligible := r.Status == converter.Failed || r.Status == converter.Cancelled
		if conflicts {
			eligible = r.Status == converter.Skipped && r.Code == "conflict"
		}
		if eligible {
			previous = append(previous, r)
			m.retryIndices = append(m.retryIndices, i)
		}
	}
	if len(previous) == 0 {
		m.notice = "No failed or cancelled files"
		if conflicts {
			m.notice = "No destination conflicts"
		}
		return m, nil
	}
	return m.plan(previous, conflicts)
}

func (m Model) newBatch() Model {
	m.state = StateSelecting
	m.selectedFiles = nil
	m.selector.ClearSelection()
	m.plans = nil
	m.results = nil
	m.retryIndices = nil
	m.err = nil
	m.output = ""
	m.notice = ""
	m.scroll = 0
	m.duration = 0
	m.progressCurrent = 0
	m.progressTotal = 0
	return m
}

type exportRow struct {
	Source      string           `json:"source"`
	Destination string           `json:"destination"`
	Engine      string           `json:"engine"`
	Status      converter.Status `json:"status"`
	Code        string           `json:"code,omitempty"`
	Error       string           `json:"error,omitempty"`
	Warnings    []string         `json:"warnings,omitempty"`
	InputSize   int64            `json:"input_bytes"`
	OutputSize  int64            `json:"output_bytes"`
	Duration    int64            `json:"duration_ms"`
	Verified    bool             `json:"verified"`
}

func (m Model) writeResults(name string) error {
	rows := make([]exportRow, len(m.results))
	for i, r := range m.results {
		rows[i] = exportRow{Source: r.Source, Destination: r.Destination, Engine: r.Engine, Status: r.Status, Code: r.Code, Warnings: r.Warnings, InputSize: r.InputSize, OutputSize: r.OutputSize, Duration: r.Duration.Milliseconds(), Verified: r.Verified}
		if r.Err != nil {
			rows[i].Error = r.Err.Error()
		}
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	err = enc.Encode(rows)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(name)
	}
	return err
}

func (m Model) exportResults() Model {
	name := "golter-results-" + time.Now().Format("20060102-150405.000000000") + ".json"
	m.notice = "Saved ./" + name
	if err := m.writeResults(name); err != nil {
		m.notice = "Export failed: " + err.Error()
	}
	return m
}
