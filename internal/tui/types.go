package tui

import (
	"github.com/sametcn99/golter/internal/converter"
	"time"
)

// State represents the current state of the application
type State int

const (
	StateSelecting State = iota
	StateSelectingAction
	StateSelectingFormat
	StateSelectingQuality
	StatePlanning
	StateReview
	StateConverting
	StateDone
	StateQuitting
)

// String returns a human-readable state name
func (s State) String() string {
	switch s {
	case StateSelecting:
		return "File Selection"
	case StateSelectingAction:
		return "Action Selection"
	case StateSelectingFormat:
		return "Format Selection"
	case StateSelectingQuality:
		return "Quality Selection"
	case StatePlanning:
		return "Checking files"
	case StateReview:
		return "Review"
	case StateConverting:
		return "Converting"
	case StateDone:
		return "Complete"
	case StateQuitting:
		return "Quitting"
	default:
		return "Unknown"
	}
}

type planned []converter.Plan

type batchResult struct {
	results  []converter.Result
	duration time.Duration
}

type fileFinished struct {
	index  int
	result converter.Result
}

type checkUpdateMsg struct {
	latest    string
	url       string
	available bool
	err       error
}
