package art

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

func TestSupportsKittyGraphics(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"kitty term", map[string]string{"TERM": "xterm-kitty"}, true},
		{"kitty window", map[string]string{"KITTY_WINDOW_ID": "1"}, true},
		{"ghostty", map[string]string{"TERM_PROGRAM": "ghostty"}, true},
		{"alacritty", map[string]string{"TERM": "alacritty"}, false},
		{"kitty in tmux", map[string]string{"TERM": "tmux-256color", "KITTY_WINDOW_ID": "1", "TMUX": "/tmp/x"}, false},
		{"opt out", map[string]string{"TERM": "xterm-kitty", "VIBEZ_KITTY_GRAPHICS": "0"}, false},
		{"force on", map[string]string{"TERM": "alacritty", "VIBEZ_KITTY_GRAPHICS": "1"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := supportsKittyGraphics(func(k string) string { return tc.env[k] }); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestKittyPlaceholders(t *testing.T) {
	id := uint32(0x123456)
	lines := KittyPlaceholders(id, Size{Width: 6, Height: 3})
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3", len(lines))
	}
	for row, line := range lines {
		if w := ansi.StringWidth(line); w != 6 {
			t.Fatalf("row %d width = %d, want 6", row, w)
		}
		if !strings.HasPrefix(line, "\x1b[38;2;18;52;86m") {
			t.Fatalf("row %d does not encode the image id: %q", row, line)
		}
		want := string([]rune{kitty.Placeholder, kitty.Diacritic(row), kitty.Diacritic(5)})
		if !strings.Contains(line, want) {
			t.Fatalf("row %d missing last cell %q", row, want)
		}
	}
	if KittyPlaceholders(0, Size{Width: 2, Height: 2}) != nil {
		t.Fatal("id 0 must not render")
	}
}

func TestKittyTransmitChunks(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 7) // incompressible enough to need several chunks
	}
	img.Set(0, 0, color.RGBA{1, 2, 3, 255})
	seq := KittyTransmit(img, 42, Size{Width: 20, Height: 10})
	if !strings.HasPrefix(seq, "\x1b_Ga=T,U=1,f=100,q=2,i=42,c=20,r=10,m=1;") {
		t.Fatalf("unexpected header: %.60q", seq)
	}
	chunks := strings.Count(seq, "\x1b_G")
	if chunks < 2 || strings.Count(seq, "m=0;") != 1 || !strings.HasSuffix(seq, "\x1b\\") {
		t.Fatalf("bad chunking: %d chunks", chunks)
	}
	if KittyTransmit(nil, 1, Size{Width: 1, Height: 1}) != "" {
		t.Fatal("nil image must not transmit")
	}
	if got := KittyDelete(42); got != "\x1b_Ga=d,d=I,q=2,i=42\x1b\\" {
		t.Fatalf("delete = %q", got)
	}
}
