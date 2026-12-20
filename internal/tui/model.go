package tui

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/sametcn99/golter/internal/converter"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/spinner"
)

// Model represents the main application model
type Model struct {
	state           State
	previousState   State
	selector        Selector
	selectedFiles   []string
	targetFormats   []string
	actionOptions   []string
	qualityOptions  []converter.Profile
	wav             converter.WAVSettings
	cursor          int
	spinner         spinner.Model
	progress        progress.Model
	progressCurrent int
	progressTotal   int
	currentFile     string
	currentStatus   string
	output          string
	err             error
	quitting        bool
	manager         *converter.Manager
	width           int
	height          int
	startTime       time.Time
	latestVersion   string
	updateUrl       string
	updateAvailable bool
	cancelCtx       context.CancelFunc
	batchCtx        context.Context
	results         []converter.Result
	retryIndices    []int
	profile         converter.Profile
	duration        time.Duration
	notice          string
	plans           []converter.Plan
	scroll          int
	nextIndex       int
	target          string
}

// NewModel creates a new Model with initial configuration
func NewModel(initialPath string) Model {
	mgr := converter.DefaultManager()

	if abs, err := filepath.Abs(initialPath); err == nil {
		initialPath = abs
	}

	// Ensure initialPath is a directory
	info, err := os.Stat(initialPath)
	if err == nil && !info.IsDir() {
		initialPath = filepath.Dir(initialPath)
	}

	s := NewSelector(initialPath, mgr.SupportedExtensions())

	// Configure spinner with custom style
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = spinnerStyle

	// Configure progress bar with gradient
	p := progress.New(
		progress.WithScaledGradient("#8B5CF6", "#10B981"),
		progress.WithoutPercentage(),
	)
	p.Width = 40

	return Model{
		state:    StateSelecting,
		selector: s,
		spinner:  sp,
		progress: p,
		manager:  mgr,
		width:    80,
		height:   24,
	}
}
