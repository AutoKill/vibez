package views

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/simone-vibes/vibez/internal/lyrics"
)

func TestLyricsModel_WordHighlightingAndSeek(t *testing.T) {
	m := NewLyrics()
	m.SetSize(60, 10)
	m.SetLyrics(&lyrics.Result{
		Synced: true,
		Lines: []lyrics.Line{
			{
				Start: 5 * time.Second,
				Text:  "first timed line",
				Words: []lyrics.Word{
					{Start: 5 * time.Second, Text: "first "},
					{Start: 6 * time.Second, Text: "timed "},
					{Start: 7 * time.Second, Text: "line"},
				},
			},
			{
				Start: 10 * time.Second,
				Text:  "second timed line",
			},
			{
				Start: 15 * time.Second,
				Text:  "third timed line",
			},
		},
	}, nil)

	m.SetPosition(6500 * time.Millisecond)
	view := m.View()
	for _, word := range []string{"first", "timed", "line"} {
		if !strings.Contains(view, word) {
			t.Errorf("view missing word %q:\n%s", word, view)
		}
	}

	// Move cursor down to "second timed line" (unfollows active line).
	_ = m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	view = m.View()
	if !strings.Contains(view, "▸ second timed line") {
		t.Errorf("expected selected indicator on second line, got:\n%s", view)
	}

	// Press Enter to seek to the selected line.
	cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected non-nil command on Enter")
	}
	msg := cmd()
	seekMsg, ok := msg.(LyricsSeekMsg)
	if !ok {
		t.Fatalf("expected LyricsSeekMsg, got %T", msg)
	}
	if seekMsg.Position != 10*time.Second {
		t.Errorf("seek position = %v, want 10s", seekMsg.Position)
	}
}

func TestLyricsModel_BottomScrollAndResumeFollow(t *testing.T) {
	lines := make([]lyrics.Line, 20)
	for i := range lines {
		lines[i] = lyrics.Line{
			Start: time.Duration(i) * time.Second,
			Text:  "line-" + string(rune('A'+i)),
		}
	}
	m := NewLyrics()
	m.SetSize(40, 10) // visibleRows = 8
	m.SetLyrics(&lyrics.Result{Synced: true, Lines: lines}, nil)
	m.SetPosition(0)

	// Jump to bottom with G: last line (index 19, "line-T") must be visible.
	_ = m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	view := m.View()
	if !strings.Contains(view, "▸ line-T") {
		t.Errorf("expected last line visible after G, got:\n%s", view)
	}

	// Back() (triggered on Esc) should re-attach follow mode without closing.
	if !m.Back() {
		t.Error("expected Back() to return true when detached from follow")
	}
	if m.Back() {
		t.Error("expected second Back() to return false when already following")
	}

	// Detach again onto line 2 ("line-C"); when playback reaches line 2, follow resumes.
	_ = m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	_ = m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.follow {
		t.Fatal("expected follow=false after scrolling ahead")
	}
	m.SetPosition(2 * time.Second)
	if !m.follow {
		t.Error("expected follow to resume when active line catches up to cursor")
	}
}

func TestLyricsModel_BinarySearchAndViewCache(t *testing.T) {
	lines := make([]lyrics.Line, 50)
	for i := range lines {
		lines[i] = lyrics.Line{
			Start: time.Duration(i*5) * time.Second,
			Text:  "lyric line",
			Words: []lyrics.Word{
				{Start: time.Duration(i*5) * time.Second, Text: "lyric "},
				{Start: time.Duration(i*5+2) * time.Second, Text: "line"},
			},
		}
	}
	m := NewLyrics()
	m.SetSize(50, 12)
	m.SetLyrics(&lyrics.Result{Synced: true, Lines: lines}, nil)

	// Seek far ahead via binary search, then step back cleanly.
	m.SetPosition(127 * time.Second)
	if m.currentIdx != 25 || m.activeWords != 2 {
		t.Fatalf("after 127s seek: idx=%d words=%d, want 25, 2", m.currentIdx, m.activeWords)
	}
	v1 := m.View()
	if m.viewDirty {
		t.Fatal("expected viewDirty=false after View()")
	}

	// Repeating the same word threshold must keep cachedView clean.
	m.SetPosition(128 * time.Second)
	if m.viewDirty {
		t.Fatal("expected SetPosition within same active word not to dirty view cache")
	}
	if v2 := m.View(); v2 != v1 {
		t.Fatal("cached View() output changed unexpectedly")
	}

	// Moving backward across lines triggers O(log n) search and dirties view.
	m.SetPosition(11 * time.Second)
	if m.currentIdx != 2 || m.activeWords != 1 || !m.viewDirty {
		t.Fatalf("after backward seek 11s: idx=%d words=%d dirty=%v", m.currentIdx, m.activeWords, m.viewDirty)
	}
}

func TestLyricsModel_WrapsSyncedLinesAndFollowsPlayback(t *testing.T) {
	m := NewLyrics()
	m.SetSize(14, 4)
	m.SetLyrics(&lyrics.Result{Synced: true, Lines: []lyrics.Line{
		{Text: "Previous line"},
		{Start: time.Second, Text: "one two three four five", Words: []lyrics.Word{
			{Start: time.Second, Text: "one two "},
			{Start: 2 * time.Second, Text: "three four "},
			{Start: 3 * time.Second, Text: "five"},
		}},
		{Start: 4 * time.Second, Text: "Last line"},
	}}, nil)
	m.SetPosition(2 * time.Second)
	view := ansi.Strip(m.View())
	for _, want := range []string{"one two", "three four", "five"} {
		if !strings.Contains(view, want+"\n") {
			t.Fatalf("wrapped lyrics missing %q in %q", want, view)
		}
	}
	for row := range strings.SplitSeq(view, "\n") {
		if ansi.StringWidth(row) > 14 {
			t.Fatalf("row wider than the panel: %q", row)
		}
	}
	m.SetSize(32, 4)
	if view := ansi.Strip(m.View()); !strings.Contains(view, "one two three four five\n") {
		t.Fatalf("wider viewport did not reflow lyrics: %q", view)
	}
}

func TestLyricsModel_ScrollsWrappedPlainLyrics(t *testing.T) {
	m := NewLyrics()
	m.SetSize(9, 2)
	m.SetLyrics(&lyrics.Result{Lines: []lyrics.Line{{Text: "first second third fourth"}}}, nil)
	if got := ansi.Strip(m.View()); got != "first\nsecond\n" {
		t.Fatalf("first viewport = %q", got)
	}
	m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if got := ansi.Strip(m.View()); got != "third\nfourth\n" {
		t.Fatalf("last viewport = %q", got)
	}
}

func TestLyricsModel_WheelScrollPausesThenResumesFollow(t *testing.T) {
	now := time.Unix(1000, 0)
	m := NewLyrics()
	m.now = func() time.Time { return now }
	m.SetSize(40, 4)
	lines := make([]lyrics.Line, 20)
	for i := range lines {
		lines[i] = lyrics.Line{Start: time.Duration(i) * time.Second, Text: fmt.Sprintf("line %02d", i)}
	}
	m.SetLyrics(&lyrics.Result{Synced: true, Lines: lines}, nil)
	m.SetPosition(10 * time.Second)
	if !strings.HasPrefix(ansi.Strip(m.View()), "line 08") {
		t.Fatalf("expected viewport centered on line 10, got:\n%s", ansi.Strip(m.View()))
	}

	m.Scroll(-5)
	if m.follow || m.cursor != -1 || m.scroll != 3 {
		t.Fatalf("after scroll: follow=%v cursor=%d scroll=%d", m.follow, m.cursor, m.scroll)
	}
	if strings.Contains(m.View(), "▸") {
		t.Fatalf("wheel scroll must not show a selection marker:\n%s", ansi.Strip(m.View()))
	}

	// Playback advancing shortly after the scroll keeps the viewport put.
	now = now.Add(time.Second)
	m.SetPosition(11 * time.Second)
	if m.follow || m.scroll != 3 {
		t.Fatalf("follow resumed too early: follow=%v scroll=%d", m.follow, m.scroll)
	}

	// Scrolling clamps at both ends.
	m.Scroll(-100)
	if m.scroll != 0 {
		t.Fatalf("scroll = %d, want 0", m.scroll)
	}
	m.Scroll(100)
	if m.scroll != m.maxScroll() {
		t.Fatalf("scroll = %d, want %d", m.scroll, m.maxScroll())
	}

	// After the idle window, follow resumes even if the line hasn't changed.
	now = now.Add(lyricsFollowResume)
	m.SetPosition(11 * time.Second)
	if !m.follow || m.cursor != 11 || m.scroll != 9 {
		t.Fatalf("after resume: follow=%v cursor=%d scroll=%d", m.follow, m.cursor, m.scroll)
	}
}

func TestLyricsModel_WheelScrollPlainLyrics(t *testing.T) {
	m := NewLyrics()
	m.SetSize(40, 3)
	m.SetLyrics(&lyrics.Result{Lines: []lyrics.Line{{Text: "a"}, {Text: "b"}, {Text: "c"}, {Text: "d"}, {Text: "e"}}}, nil)
	m.Scroll(1)
	if got := ansi.Strip(m.View()); !strings.HasPrefix(got, "b\n") {
		t.Fatalf("expected view to start at b, got:\n%s", got)
	}
	m.Scroll(10)
	if m.scroll != 2 {
		t.Fatalf("scroll = %d, want 2", m.scroll)
	}
}
