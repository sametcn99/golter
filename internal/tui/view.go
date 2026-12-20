package tui

import (
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"path/filepath"
	"strings"
	"time"

	"github.com/sametcn99/golter/internal/converter"
	"github.com/sametcn99/golter/internal/version"
)

func (m Model) View() string {
	if m.quitting {
		return ""
	}

	var s strings.Builder

	// Header with branding
	versionInfo := fmt.Sprintf(" v%s", version.Current)
	if m.updateAvailable {
		linkText := fmt.Sprintf("(Update available: v%s)", m.latestVersion)
		link := fmt.Sprintf("\x1b]8;;%s\x1b\\%s\x1b]8;;\x1b\\", m.updateUrl, linkText)
		versionInfo += " " + link
	}
	header := headerStyle.Render(" " + iconConvert + " Golter - File Converter" + versionInfo + " ")
	s.WriteString("\n" + header + "\n\n")

	switch m.state {
	case StateSelecting:
		m.renderSelectingState(&s)

	case StateSelectingAction:
		m.renderActionState(&s)

	case StateSelectingFormat:
		m.renderFormatState(&s)

	case StateSelectingQuality:
		m.renderQualityState(&s)

	case StatePlanning:
		s.WriteString(m.spinner.View() + " " + m.currentStatus + "  Ctrl+C to cancel")
	case StateReview:
		s.WriteString(stateTitleStyle.Render("Review before conversion") + "\n" + m.visibleLines())
	case StateConverting:
		m.renderConvertingState(&s)

	case StateDone:
		m.renderDoneState(&s)

	case StateQuitting:
		m.renderQuittingState(&s)
	}

	// Footer with keyboard shortcuts
	if m.state != StateQuitting && m.state != StateConverting {
		s.WriteString("\n")
		footer := m.renderFooter()
		s.WriteString(footer)
	}

	return s.String()
}

func (m Model) renderSelectingState(s *strings.Builder) {
	s.WriteString(stateTitleStyle.Render("Select files to convert") + "\n")
	s.WriteString(m.selector.View())
	s.WriteString("\n")

	// Selected files info
	selectedCount := len(m.selector.SelectedFiles())
	if selectedCount == 0 {
		s.WriteString(mutedStyle.Render("  (Files of the same type only can be selected together)") + "\n")
		s.WriteString(mutedStyle.Render("  Select files using Space, then press 'c' to continue") + "\n")
	}
}

func (m Model) renderActionState(s *strings.Builder) {
	if len(m.actionOptions) == 0 {
		s.WriteString(errorStyle.Render("  Selected files have no common conversion or compression option. Press Esc to change the selection.") + "\n")
		return
	}

	// Header
	fileCount := len(m.selectedFiles)
	fileType := m.selector.GetSelectedFileType()
	s.WriteString(stateTitleStyle.Render(fmt.Sprintf("Choose action for %d %s", fileCount, fileType.String())) + "\n\n")

	// Action list with visual styling (consistent spacing to prevent shift)
	for i, action := range m.actionOptions {
		if m.cursor == i {
			s.WriteString(selectedMenuItemStyle.Render(action) + "\n")
		} else {
			s.WriteString(menuItemStyle.Render(action) + "\n")
		}
	}
}

func (m Model) renderFormatState(s *strings.Builder) {
	fileCount := len(m.selectedFiles)

	s.WriteString(stateTitleStyle.Render("Select target format") + "\n")
	s.WriteString(mutedStyle.Render(fmt.Sprintf("  Converting %d file(s)", fileCount)) + "\n\n")

	for i, format := range m.targetFormats {
		icon := getFormatIcon(format)
		formatDisplay := fmt.Sprintf("%s  %s", icon, format)

		if m.cursor == i {
			s.WriteString(selectedMenuItemStyle.Render(formatDisplay) + "\n")
		} else {
			s.WriteString(menuItemStyle.Render(formatDisplay) + "\n")
		}
	}
}

func (m Model) renderQualityState(s *strings.Builder) {
	title := "Select compression quality"
	if m.target != "" {
		title = "Select output profile for " + m.target
	}
	s.WriteString(stateTitleStyle.Render(title) + "\n")
	s.WriteString(mutedStyle.Render(fmt.Sprintf("  Processing %d file(s)", len(m.selectedFiles))) + "\n\n")

	for i, q := range m.qualityOptions {
		label := string(q)
		if q == converter.Custom {
			label += "  ← " + m.wav.String() + " →"
		}
		if m.cursor == i {
			s.WriteString(selectedMenuItemStyle.Render(label) + "\n")
		} else {
			s.WriteString(menuItemStyle.Render(label) + "\n")
		}
	}
}

func (m Model) renderConvertingState(s *strings.Builder) {
	s.WriteString(stateTitleStyle.Render("Converting files...") + "\n\n")

	// Spinner and status
	s.WriteString(fmt.Sprintf("  %s %s\n\n", m.spinner.View(), m.currentStatus))

	// Progress bar
	if m.progressTotal > 0 {
		progressPercent := float64(m.progressCurrent) / float64(m.progressTotal)
		s.WriteString("  " + m.progress.ViewAs(progressPercent) + "\n")
		s.WriteString(progressTextStyle.Render(fmt.Sprintf("  %d / %d files processed", m.progressCurrent, m.progressTotal)) + "\n\n")
	}

	// Current file being processed
	if m.currentFile != "" {
		s.WriteString(currentFileStyle.Render(fmt.Sprintf("  Last finished: %s", filepath.Base(m.currentFile))) + "\n")
	}

	// Elapsed time
	elapsed := time.Since(m.startTime)
	s.WriteString(mutedStyle.Render(fmt.Sprintf("\n  Elapsed: %s", formatDuration(elapsed))) + "\n")

	// Cancel hint
	s.WriteString("\n" + mutedStyle.Render("  Press Ctrl+C to cancel") + "\n")
}

func (m Model) reportLines() []string {
	text := m.output
	if m.state == StateReview {
		var lines []string
		for _, p := range m.plans {
			label := fmt.Sprintf("%s → %s · %s %s", filepath.Base(p.Source), filepath.Base(p.Destination), p.Engine, p.Profile)
			if p.Profile == converter.Custom {
				label += " " + p.WAV.String()
			}
			if p.Err != nil {
				label += " · will not run: " + p.Err.Error()
			}
			lines = append(lines, label)
			for _, w := range p.Warnings {
				lines = append(lines, "  "+w)
			}
		}
		text = strings.Join(lines, "\n")
	}
	return strings.Split(ansi.Hardwrap(ansi.Strip(text), max(m.width-8, 10), true), "\n")
}

func (m Model) maxScroll() int { return max(0, len(m.reportLines())-max(4, m.height-11)) }
func (m Model) visibleLines() string {
	lines := m.reportLines()
	size := max(4, m.height-11)
	start := min(m.scroll, max(0, len(lines)-size))
	end := min(len(lines), start+size)
	out := strings.Join(lines[start:end], "\n")
	if len(lines) > size {
		out += fmt.Sprintf("\n↑↓  %d–%d / %d", start+1, end, len(lines))
	}
	return out
}

func (m Model) renderDoneState(s *strings.Builder) {
	if m.err != nil {
		s.WriteString(errorStyle.Render("No files converted") + "\n")
	} else {
		s.WriteString(stateTitleStyle.Render("Conversion results") + "\n")
	}
	if m.notice != "" {
		s.WriteString(ansi.Strip(m.notice) + "\n")
	}
	s.WriteString(m.visibleLines() + "\n")
}

func (m Model) renderQuittingState(s *strings.Builder) {
	confirmBox := confirmStyle.Render(
		infoStyle.Render(iconWarning+" Quit Confirmation") + "\n\n" +
			"Are you sure you want to quit?\n\n" +
			mutedStyle.Render("Press 'y' or Enter to confirm, 'n' or Esc to cancel"),
	)
	s.WriteString(confirmBox + "\n")
}

func (m Model) renderFooter() string {
	var shortcuts []string

	switch m.state {
	case StateSelecting:
		shortcuts = []string{
			RenderHelpKey("↑↓/jk", "Navigate"),
			RenderHelpKey("Space", "Select"),
			RenderHelpKey("a", "Select all"),
			RenderHelpKey("d", "Deselect"),
			RenderHelpKey("Enter", "Open folder"),
			RenderHelpKey("c", "Confirm"),
			RenderHelpKey("/", "Filter"),
			RenderHelpKey("q", "Quit"),
		}
	case StateSelectingAction, StateSelectingFormat, StateSelectingQuality:
		shortcuts = []string{
			RenderHelpKey("↑↓/jk", "Navigate"),
			RenderHelpKey("Enter", "Select"),
			RenderHelpKey("Esc", "Back"),
			RenderHelpKey("q", "Quit"),
		}
	case StateReview:
		shortcuts = []string{RenderHelpKey("Enter", "Continue"), RenderHelpKey("Esc", "Back"), RenderHelpKey("↑↓", "Scroll")}
	case StateDone:
		shortcuts = []string{
			RenderHelpKey("R", "Retry failed"),
			RenderHelpKey("C", "Resolve conflicts"),
			RenderHelpKey("E", "Export JSON"),
			RenderHelpKey("N", "New"),
			RenderHelpKey("q", "Quit"),
		}
	}

	separator := helpSeparatorStyle.Render(" │ ")
	return helpStyle.Render(strings.Join(shortcuts, separator))
}
