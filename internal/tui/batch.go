package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sametcn99/golter/internal/converter"
)

func selectionOptions(files []string, manager *converter.Manager) (targets, actions []string) {
	if len(files) == 0 {
		return
	}
	targets = manager.GetSupportedTargetFormats(filepath.Ext(files[0]))
	compress := true
	for _, file := range files {
		ext := filepath.Ext(file)
		available := manager.GetSupportedTargetFormats(ext)
		targets = slices.DeleteFunc(targets, func(target string) bool { return !slices.Contains(available, target) })
		if _, err := manager.FindConverter(ext, ext); err != nil {
			compress = false
		}
	}
	slices.Sort(targets)
	if len(targets) > 0 {
		actions = append(actions, iconConvert+"  Convert Format")
	}
	if compress {
		actions = append(actions, iconCompress+"  Compress Files")
	}
	return
}

func (m Model) chooseProfile(target string) (tea.Model, tea.Cmd) {
	m.target = target
	m.qualityOptions = converter.CommonProfiles(m.selectedFiles, target)
	m.wav = converter.WAVSettings{Rate: 48000, Bits: 24}
	if len(m.qualityOptions) == 1 {
		return m.prepare(m.qualityOptions[0])
	}
	if len(m.qualityOptions) == 0 {
		return m.prepare("")
	}
	m.state = StateSelectingQuality
	m.cursor = 0
	return m, nil
}

func (m Model) prepare(profile converter.Profile) (tea.Model, tea.Cmd) {
	m.profile = profile
	m.retryIndices = nil
	m.duration = 0
	return m.plan(nil, false)
}

func (m Model) plan(previous []converter.Result, resolve bool) (tea.Model, tea.Cmd) {
	m.notice = ""
	m.state = StatePlanning
	m.scroll = 0
	m.currentStatus = "Checking inputs and dependencies..."
	m.batchCtx, m.cancelCtx = context.WithCancel(context.Background())
	return m, func() tea.Msg {
		var plans []converter.Plan
		if previous == nil {
			plans = m.manager.PlanBatch(m.batchCtx, m.selectedFiles, m.target, m.profile)
		} else {
			plans = m.manager.Replan(m.batchCtx, previous, m.target, m.profile, resolve)
		}
		if m.profile == converter.Custom {
			for i := range plans {
				plans[i].WAV = m.wav
			}
		}
		return planned(plans)
	}
}

func (m Model) startBatch() (tea.Model, tea.Cmd) {
	m.state = StateConverting
	m.startTime = time.Now()
	m.currentStatus = "Converting files..."
	m.currentFile = ""
	m.progressCurrent = 0
	m.progressTotal = len(m.plans)
	if len(m.retryIndices) == 0 {
		m.results = make([]converter.Result, len(m.plans))
	} else {
		m.results = slices.Clone(m.results)
	}
	m.nextIndex = 0
	slots := converter.BatchSlots(m.plans)
	var cmds []tea.Cmd
	for range min(slots, len(m.plans)) {
		cmds = append(cmds, m.nextFile())
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) nextFile() tea.Cmd {
	if m.nextIndex >= len(m.plans) {
		return nil
	}
	index := m.nextIndex
	m.nextIndex++
	job, ctx := m.plans[index], m.batchCtx
	return func() tea.Msg { return fileFinished{index, job.Execute(ctx)} }
}

func (m *Model) finish(b batchResult) {
	m.results = b.results
	m.retryIndices = nil
	m.duration += b.duration
	m.state = StateDone
	m.scroll = 0
	counts := map[converter.Status]int{}
	var lines []string
	for _, r := range b.results {
		counts[r.Status]++
		name := filepath.Base(r.Source)
		if r.Err != nil {
			lines = append(lines, fmt.Sprintf("%s · %s · %s", name, r.Status, r.Err))
			continue
		}
		lines = append(lines, fmt.Sprintf("%s → %s · %s · %s · %s → %s (%+d B) · %s", name, filepath.Base(r.Destination), r.Engine, r.Status, FormatSize(r.InputSize), FormatSize(r.OutputSize), r.OutputSize-r.InputSize, formatDuration(r.Duration)))
		for _, warning := range r.Warnings {
			lines = append(lines, "  "+warning)
		}
	}
	n := counts[converter.Success] + counts[converter.Warning]
	title := fmt.Sprintf("Converted %d/%d files in %s", n, len(b.results), formatDuration(m.duration))
	if counts[converter.Success] == len(b.results) {
		title = fmt.Sprintf("Successfully converted %d files in %s", n, formatDuration(m.duration))
	}
	m.output = fmt.Sprintf("%s\n%d OK · %d warnings · %d skipped · %d cancelled · %d failed\n\n%s", title, counts[converter.Success], counts[converter.Warning], counts[converter.Skipped], counts[converter.Cancelled], counts[converter.Failed], strings.Join(lines, "\n"))
	m.err = nil
	if n == 0 {
		m.err = fmt.Errorf("%s", m.output)
	}
}
