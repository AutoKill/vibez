package tui

import (
	"image"
	"math/rand/v2"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/simone-vibes/vibez/internal/tui/art"
)

// kittyArtState tracks the cover currently uploaded to the terminal through
// the kitty graphics protocol. The hero draws placeholder cells for id; the
// terminal fills them with the image scaled to size.
type kittyArtState struct {
	nextID uint32
	id     uint32
	img    image.Image
	size   art.Size
}

// enableKittyArt switches the cover renderer to kitty graphics placeholders.
func (m *Model) enableKittyArt() {
	m.kittyArt = true
	// Start at a random ID so another program's images in the same kitty
	// window are unlikely to collide with ours.
	m.kitty.nextID = 1 + rand.Uint32N(art.MaxKittyImageID-(1<<16)) //nolint:gosec // not security sensitive
	m.renderArt = m.renderKittyPlaceholders
}

func (m *Model) renderKittyPlaceholders(_ image.Image, size art.Size) []string {
	if m.kitty.id != 0 && m.kitty.size == size {
		if lines := art.KittyPlaceholders(m.kitty.id, size); lines != nil {
			return lines
		}
	}
	blank := strings.Repeat(" ", size.Width)
	lines := make([]string, size.Height)
	for i := range lines {
		lines[i] = blank
	}
	return lines
}

// kittyArtCmd keeps the uploaded image in step with what the hero will draw:
// it uploads the cover when the track or art size changes and frees the old
// upload. It returns nil when nothing changed.
func (m *Model) kittyArtCmd() tea.Cmd {
	if !m.kittyArt {
		return nil
	}
	var wantImg image.Image
	var wantSize art.Size
	if m.artwork.img != nil && m.width > 0 {
		if ok, rows, cols := m.canFitSideBySideArt(max(0, m.width-4), m.nowPlayingHeight()); ok {
			wantImg = m.artwork.img
			wantSize = art.Size{Width: cols, Height: rows}
		}
	}
	if wantImg == m.kitty.img && wantSize == m.kitty.size {
		return nil
	}

	seq := art.KittyDelete(m.kitty.id)
	m.kitty.id, m.kitty.img, m.kitty.size = 0, nil, art.Size{}
	if wantImg != nil {
		id := m.kitty.nextID
		m.kitty.nextID++
		if m.kitty.nextID > art.MaxKittyImageID {
			m.kitty.nextID = 1
		}
		if up := art.KittyTransmit(wantImg, id, wantSize); up != "" {
			seq += up
			m.kitty.id = id
		}
		// Remember the attempt even if encoding failed, so we don't retry
		// on every message.
		m.kitty.img, m.kitty.size = wantImg, wantSize
	}
	// Placeholders carry the image ID, so cached art lines are stale now.
	m.artwork.rendered = map[art.Size][]string{}
	m.artwork.renderedOrder = nil
	if seq == "" {
		return nil
	}
	return tea.Raw(seq)
}

// ReleaseGraphics frees any image the final model left uploaded in the
// terminal. Call it with the model returned by tea.Program.Run.
func ReleaseGraphics(final tea.Model) {
	m, ok := final.(*Model)
	if !ok || m == nil || m.kitty.id == 0 {
		return
	}
	_, _ = os.Stdout.WriteString(art.KittyDelete(m.kitty.id))
	m.kitty.id = 0
}
