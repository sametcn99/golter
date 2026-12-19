package main

import (
	"fmt"
	"os"

	"github.com/sametcn99/golter/internal/tui"
	"github.com/sametcn99/golter/internal/version"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("golter", version.Current)
		return
	}

	// Get initial path from args or use current directory
	initialPath := ""
	if len(os.Args) > 1 {
		initialPath = os.Args[1]
	}

	model := tui.NewModel(initialPath)
	p := tea.NewProgram(model, tea.WithAltScreen())

	if _, err := p.Run(); err != nil {
		fmt.Printf("Error running program: %v\n", err)
		os.Exit(1)
	}
}
