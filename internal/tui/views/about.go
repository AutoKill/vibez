package views

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/simone-vibes/vibez/internal/tui/styles"
	"github.com/simone-vibes/vibez/internal/version"
)

// AboutModel renders the About & support information.
type AboutModel struct {
	width  int
	height int
	sized  bool
}

func NewAbout() *AboutModel {
	return &AboutModel{}
}

func (a *AboutModel) SetSize(w, h int) {
	if a.sized && a.width == w && a.height == h {
		return
	}
	a.sized = true
	a.width = w
	a.height = h
}

func (a *AboutModel) Update(tea.KeyPressMsg) tea.Cmd {
	return nil
}

func (a *AboutModel) View() string {
	muted := styles.QueueItemMuted
	normal := lipgloss.NewStyle().Foreground(styles.ColorFg)
	primary := lipgloss.NewStyle().Foreground(styles.ColorPrimary).Bold(true)
	secondary := lipgloss.NewStyle().Foreground(styles.ColorSecondary)

	var sb strings.Builder

	contentLines := []string{
		primary.Render("vibez ♪"),
		muted.Render(fmt.Sprintf("version %s", version.Version)),
		"",
		normal.Render("Apple Music in your terminal."),
		normal.Render("Vibe-driven. Keyboard-first."),
		"",
		secondary.Render("made with ❤️ by simonepelosi"),
		"",
		muted.Render("If you enjoy vibez, consider supporting its development:"),
		primary.Render("☕ Donate on Ko-fi: ") + lipgloss.NewStyle().Foreground(styles.ColorSubtle).Underline(true).Render("https://ko-fi.com/pelpsi"),
	}

	neededHeight := len(contentLines)
	topPad := max(0, (a.height-neededHeight)/2)

	for range topPad {
		sb.WriteByte('\n')
	}

	for _, line := range contentLines {
		sb.WriteString(centerStrAbout(line, a.width) + "\n")
	}

	return sb.String()
}

func centerStrAbout(s string, width int) string {
	w := lipgloss.Width(s)
	pad := max(0, (width-w)/2)
	return strings.Repeat(" ", pad) + s
}
