package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/sametcn99/golter/internal/converter"
)

func getFormatIcon(format string) string {
	switch strings.ToLower(format) {
	case ".jpg", ".jpeg":
		return "🖼️ "
	case ".png":
		return "🖼️ "
	case ".webp":
		return "🖼️ "
	case ".gif":
		return iconGIF
	case ".mp4", ".avi", ".mkv", ".webm", ".mov":
		return iconVideo
	case ".pdf":
		return iconPDF
	case ".md":
		return iconMarkdown
	case ".html":
		return iconHTML
	case ".epub":
		return iconEPUB
	case ".mobi", ".azw", ".azw3", ".fb2":
		return iconEPUB
	case ".csv":
		return iconCSV
	case ".xlsx", ".xls":
		return iconExcel
	case ".mp3", ".wav", ".ogg", ".flac", ".m4a", ".aac":
		return iconAudio
	default:
		return iconFile
	}
}

// formatDuration returns a human-readable duration string
func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	} else if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Seconds())
	} else {
		mins := int(d.Minutes())
		secs := int(d.Seconds()) % 60
		return fmt.Sprintf("%dm %ds", mins, secs)
	}
}

// FormatSize returns a human-readable file size with appropriate unit
func FormatSize(size int64) string {
	const (
		KB int64 = 1024
		MB       = KB * 1024
		GB       = MB * 1024
		TB       = GB * 1024
	)

	switch {
	case size >= TB:
		return fmt.Sprintf("%.2f TB", float64(size)/float64(TB))
	case size >= GB:
		return fmt.Sprintf("%.2f GB", float64(size)/float64(GB))
	case size >= MB:
		return fmt.Sprintf("%.2f MB", float64(size)/float64(MB))
	case size >= KB:
		return fmt.Sprintf("%.1f KB", float64(size)/float64(KB))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

// RenderHelpKey renders a keyboard shortcut in a consistent style
func RenderHelpKey(key, desc string) string {
	return helpKeyStyle.Render(key) + helpDescStyle.Render(" "+desc)
}

func GetFileCategory(ext string) string {
	if family := converter.Category(ext); family != "" {
		return string(family)
	}
	return "other"
}
