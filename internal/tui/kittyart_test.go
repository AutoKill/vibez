package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/kitty"
)

func TestKittyArt_UploadsCoverAndDrawsPlaceholders(t *testing.T) {
	m := newModernTestModel(t, newMockPlayer(), 140, 40)
	m.artMode = true
	m.enableKittyArt()

	cmd := m.kittyArtCmd()
	if cmd == nil {
		t.Fatal("expected an upload command for the cover")
	}
	raw, ok := cmd().(tea.RawMsg)
	if !ok || !strings.Contains(raw.Msg.(string), "a=T,U=1") {
		t.Fatalf("expected a kitty upload, got %#v", cmd())
	}
	if m.kitty.id == 0 {
		t.Fatal("kitty image id not recorded")
	}
	if m.kittyArtCmd() != nil {
		t.Fatal("unchanged state must not upload again")
	}

	view := m.renderModernLayout()
	if !strings.ContainsRune(view, kitty.Placeholder) {
		t.Fatal("hero does not draw placeholder cells")
	}

	// A resize changes the art size: the old image is freed, a new one sent.
	oldID := m.kitty.id
	m.width, m.height = 120, 30
	cmd = m.kittyArtCmd()
	if cmd == nil {
		t.Fatal("expected a re-upload after resize")
	}
	seq := cmd().(tea.RawMsg).Msg.(string)
	if !strings.HasPrefix(seq, "\x1b_Ga=d,d=I") || m.kitty.id == oldID {
		t.Fatalf("resize should delete the old image and upload a new one: %.40q", seq)
	}

	// Turning art off frees the image.
	m.artMode = false
	cmd = m.kittyArtCmd()
	if cmd == nil || m.kitty.id != 0 {
		t.Fatal("disabling art should delete the uploaded image")
	}
}
