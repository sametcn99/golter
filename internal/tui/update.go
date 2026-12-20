package tui

import (
	"os"
	"time"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sametcn99/golter/internal/converter"
	"github.com/sametcn99/golter/internal/version"
)

func (m Model) Init() tea.Cmd {
	if os.Getenv("GOLTER_OFFLINE") == "1" {
		return m.spinner.Tick
	}
	return tea.Batch(
		m.spinner.Tick,
		checkUpdatesCmd,
	)
}

func checkUpdatesCmd() tea.Msg {
	latest, url, available, err := version.CheckForUpdates()
	return checkUpdateMsg{latest, url, available, err}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		// Update progress bar width responsively
		m.progress.Width = msg.Width - 30
		if m.progress.Width > 50 {
			m.progress.Width = 50
		}
		if m.progress.Width < 20 {
			m.progress.Width = 20
		}

	case tea.KeyMsg:
		if m.state == StateSelecting && m.selector.list.FilterState() == list.Filtering && msg.String() != "ctrl+c" {
			var cmd tea.Cmd
			m.selector, cmd = m.selector.Update(msg)
			return m, cmd
		}
		if m.state == StateQuitting {
			switch msg.String() {
			case "y", "Y", "enter":
				if m.cancelCtx != nil {
					m.cancelCtx()
				}
				m.quitting = true
				return m, tea.Quit
			case "n", "N", "esc":
				m.state = m.previousState
				return m, nil
			}
			return m, nil
		}

		if m.state == StateReview || m.state == StateDone {
			switch msg.String() {
			case "up", "k":
				m.scroll = max(0, m.scroll-1)
				return m, nil
			case "down", "j":
				m.scroll = min(m.scroll+1, m.maxScroll())
				return m, nil
			}
		}
		if m.state == StateDone {
			switch msg.String() {
			case "r", "R":
				return m.retry(false)
			case "c", "C":
				return m.retry(true)
			case "e", "E":
				return m.exportResults(), nil
			case "n", "N":
				return m.newBatch(), nil
			}
		}
		if m.state == StateReview && msg.String() == "enter" {
			return m.startBatch()
		}
		// Universal back handling
		if msg.String() == "esc" || msg.String() == "backspace" {
			switch m.state {
			case StateSelectingAction:
				m.state = StateSelecting
				m.cursor = 0
				return m, nil
			case StateSelectingFormat:
				m.state = StateSelectingAction
				m.cursor = 0
				return m, nil
			case StateReview:
				m.cancelCtx()
				m.cancelCtx = nil
				m.batchCtx = nil
				m.plans = nil
				if len(m.retryIndices) > 0 {
					m.retryIndices = nil
					m.state = StateDone
					m.scroll = 0
					return m, nil
				}
				m.state = StateSelectingAction
				m.cursor = 0
				return m, nil
			case StateSelectingQuality:
				if m.target != "" {
					m.state = StateSelectingFormat
				} else {
					m.state = StateSelectingAction
				}
				m.cursor = 0
				return m, nil
			case StateDone:
				return m.newBatch(), nil
			}
		}

		// Quit handling
		if m.state != StateConverting && m.state != StatePlanning {
			switch msg.String() {
			case "ctrl+c", "q":
				m.previousState = m.state
				m.state = StateQuitting
				return m, nil
			}
		} else {
			if msg.String() == "ctrl+c" {
				m.currentStatus = "Cancelling..."
				if m.cancelCtx != nil {
					m.cancelCtx()
				}
				return m, nil
			}
		}

	case planned:
		m.plans = msg
		if len(m.retryIndices) > 0 {
			if m.batchCtx.Err() != nil {
				m.cancelCtx()
				m.cancelCtx = nil
				m.batchCtx = nil
				m.plans = nil
				m.retryIndices = nil
				m.state = StateDone
				m.notice = "Review cancelled"
			} else {
				m.state = StateReview
			}
			return m, nil
		}
		if m.batchCtx.Err() == nil {
			for _, p := range msg {
				if p.Err != nil || len(p.Warnings) > 0 {
					m.state = StateReview
					return m, nil
				}
			}
		}
		return m.startBatch()
	case fileFinished:
		m.results[m.resultIndex(msg.index)] = msg.result
		m.progressCurrent++
		m.currentFile = msg.result.Source
		if m.batchCtx.Err() != nil {
			for m.nextIndex < len(m.plans) {
				i := m.nextIndex
				m.results[m.resultIndex(i)] = m.plans[i].Execute(m.batchCtx)
				m.progressCurrent++
				m.nextIndex++
			}
		}
		if m.batchCtx.Err() == nil {
			m.currentStatus = "Converting files..."
		}
		if m.progressCurrent == m.progressTotal {
			finished := batchResult{m.results, time.Since(m.startTime)}
			m.cancelCtx()
			m.cancelCtx = nil
			m.batchCtx = nil
			return m.Update(finished)
		}
		cmd := m.nextFile()
		return m, cmd

	case batchResult:
		m.finish(msg)
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case checkUpdateMsg:
		if msg.err == nil && msg.available {
			m.latestVersion = msg.latest
			m.updateUrl = msg.url
			m.updateAvailable = true
		}
		return m, nil
	}

	// State-specific handling
	switch m.state {
	case StateSelecting:
		var cmd tea.Cmd
		m.selector, cmd = m.selector.Update(msg)

		// Check for "c" key to confirm selection
		if keyMsg, ok := msg.(tea.KeyMsg); ok && keyMsg.String() == "c" {
			files := m.selector.SelectedFiles()
			if len(files) > 0 {
				m.selectedFiles = files
				m.state = StateSelectingAction
				m.cursor = 0

				m.targetFormats, m.actionOptions = selectionOptions(files, m.manager)
				return m, nil
			}
		}
		return m, cmd

	case StateSelectingAction:
		if keyMsg, ok := msg.(tea.KeyMsg); ok {
			switch keyMsg.String() {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "down", "j":
				if m.cursor < len(m.actionOptions)-1 {
					m.cursor++
				}
			case "enter":
				if len(m.actionOptions) == 0 {
					return m, nil
				}
				if len(m.targetFormats) > 0 && m.cursor == 0 {
					m.state = StateSelectingFormat
					m.cursor = 0
					return m, nil
				}
				return m.chooseProfile("")
			}
		}
	case StateSelectingFormat:
		if keyMsg, ok := msg.(tea.KeyMsg); ok {
			switch keyMsg.String() {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "down", "j":
				if m.cursor < len(m.targetFormats)-1 {
					m.cursor++
				}
			case "enter":
				return m.chooseProfile(m.targetFormats[m.cursor])
			}
		}

	case StateSelectingQuality:
		if keyMsg, ok := msg.(tea.KeyMsg); ok {
			switch keyMsg.String() {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "down", "j":
				if m.cursor < len(m.qualityOptions)-1 {
					m.cursor++
				}
			case "left", "right":
				if m.qualityOptions[m.cursor] == converter.Custom {
					m.wav = m.wav.Next(keyMsg.String() == "right")
				}
			case "enter":
				return m.prepare(m.qualityOptions[m.cursor])
			}
		}

	case StateConverting:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	}

	return m, nil
}
