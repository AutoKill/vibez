package views

import (
	"image/color"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/simone-vibes/vibez/internal/lyrics"
	"github.com/simone-vibes/vibez/internal/provider"
	"github.com/simone-vibes/vibez/internal/tui/styles"
)

// LyricsSeekMsg is emitted when the user presses Enter on a synced lyric line
// to seek playback to that line's timestamp.
type LyricsSeekMsg struct {
	Position time.Duration
}

type lyricRow struct {
	line  int
	text  string
	start int // byte offset within the original lyric line
}

// LyricsModel renders a scrollable lyrics panel.
// Call SetLoading when a fetch starts, SetLyrics when it completes, and
// SetPosition on every player-state update so the current line is highlighted.
type LyricsModel struct {
	lines       []lyrics.Line
	synced      bool
	sorted      bool
	loading     bool
	errMsg      string
	pos         time.Duration
	currentIdx  int  // index of the currently active line (-1 = none)
	activeWords int  // number of highlighted words on active line
	cursor      int  // index of the user-selected line (-1 = none)
	follow      bool // true when viewport/cursor follows playback automatically
	scroll      int  // index of the top visible wrapped row
	rows        []lyricRow
	lineRows    []int // first wrapped row for each lyric line, followed by the total row count
	width       int
	height      int

	// manualScrollAt records the last free (mouse-wheel) scroll; auto-follow
	// resumes lyricsFollowResume after it.
	manualScrollAt time.Time
	now            func() time.Time

	viewDirty          bool
	cachedView         string
	cachedFg           color.Color
	cachedPlayingFg    color.Color
	cachedCurrentStyle lipgloss.Style
}

func NewLyrics() *LyricsModel {
	return &LyricsModel{currentIdx: -1, cursor: -1, follow: true, viewDirty: true, now: time.Now}
}

// lyricsFollowResume is how long auto-follow stays paused after a wheel scroll.
const lyricsFollowResume = 4 * time.Second

func (l *LyricsModel) clock() time.Time {
	if l.now == nil {
		return time.Now()
	}
	return l.now()
}

// Scroll moves the viewport by delta wrapped rows without moving the selection.
// For synced lyrics it pauses auto-follow; following resumes
// lyricsFollowResume after the last scroll.
func (l *LyricsModel) Scroll(delta int) {
	if len(l.rows) == 0 {
		return
	}
	next := max(0, min(l.scroll+delta, l.maxScroll()))
	changed := next != l.scroll
	if l.synced {
		changed = changed || l.follow || l.cursor >= 0
		l.follow = false
		l.cursor = -1
		l.manualScrollAt = l.clock()
	}
	l.scroll = next
	if changed {
		l.invalidateView()
	}
}

func (l *LyricsModel) invalidateView() {
	l.viewDirty = true
}

func linesAreSorted(lines []lyrics.Line) bool {
	for i := 1; i < len(lines); i++ {
		if lines[i].Start < lines[i-1].Start {
			return false
		}
	}
	return true
}

func countActiveWords(words []lyrics.Word, pos time.Duration) int {
	n := 0
	for _, w := range words {
		if w.Start <= pos {
			n++
		}
	}
	return n
}

// SetLoading transitions the panel into a fetching state.
func (l *LyricsModel) SetLoading() {
	l.resetState(true)
}

// Reset clears loaded lyrics and error state.
func (l *LyricsModel) Reset() {
	l.resetState(false)
}

func (l *LyricsModel) resetState(loading bool) {
	l.loading = loading
	l.lines = nil
	l.rows = nil
	l.lineRows = nil
	l.synced = false
	l.sorted = false
	l.errMsg = ""
	l.pos = 0
	l.currentIdx = -1
	l.activeWords = 0
	l.cursor = -1
	l.follow = true
	l.scroll = 0
	l.cachedView = ""
	l.invalidateView()
}

// SetLyrics transitions the panel to the loaded (or error) state.
func (l *LyricsModel) SetLyrics(res *lyrics.Result, err error) {
	l.loading = false
	if err != nil {
		l.errMsg = provider.Clean(err.Error())
		l.lines = nil
		l.rows = nil
		l.lineRows = nil
		l.sorted = false
		l.invalidateView()
		return
	}
	l.lines = res.Lines
	l.synced = res.Synced
	l.wrapLines()
	l.sorted = linesAreSorted(res.Lines)
	l.errMsg = ""
	l.pos = 0
	l.currentIdx = -1
	l.activeWords = 0
	l.cursor = -1
	l.follow = true
	l.scroll = 0
	l.invalidateView()
}

func (l *LyricsModel) findLineIndex(pos time.Duration) int {
	n := len(l.lines)
	if n == 0 {
		return -1
	}
	if !l.sorted {
		idx := -1
		for i, line := range l.lines {
			if line.Start > pos {
				break
			}
			idx = i
		}
		return idx
	}
	// Fast path: unchanged or advanced by a single line.
	cur := l.currentIdx
	if cur >= 0 && cur < n && l.lines[cur].Start <= pos {
		if cur+1 == n || l.lines[cur+1].Start > pos {
			return cur
		}
		if cur+2 == n || l.lines[cur+2].Start > pos {
			return cur + 1
		}
	}
	return sort.Search(n, func(i int) bool { return l.lines[i].Start > pos }) - 1
}

// SetPosition updates which line (and word) is highlighted based on the
// playback position. No-op for plain (unsynced) lyrics.
func (l *LyricsModel) SetPosition(pos time.Duration) {
	if !l.synced || len(l.lines) == 0 {
		return
	}
	l.pos = pos
	idx := l.findLineIndex(pos)
	if !l.follow && l.cursor < 0 && l.clock().Sub(l.manualScrollAt) >= lyricsFollowResume {
		l.follow = true
		l.cursor = idx
		l.centerOn(idx)
		l.invalidateView()
	}
	if idx == l.currentIdx {
		if idx >= 0 && len(l.lines[idx].Words) > 0 {
			if wc := countActiveWords(l.lines[idx].Words, pos); wc != l.activeWords {
				l.activeWords = wc
				l.invalidateView()
			}
		}
		return
	}
	l.currentIdx = idx
	if idx >= 0 && len(l.lines[idx].Words) > 0 {
		l.activeWords = countActiveWords(l.lines[idx].Words, pos)
	} else {
		l.activeWords = 0
	}
	if !l.follow && l.cursor >= 0 && idx == l.cursor {
		l.follow = true
	}
	if l.follow {
		l.cursor = idx
		l.centerOn(idx)
	}
	l.invalidateView()
}

// Back resumes auto-following the active lyric line when the user has scrolled
// away; returns false when already following so the caller can close the panel.
func (l *LyricsModel) Back() bool {
	if !l.synced || l.follow || len(l.lines) == 0 {
		return false
	}
	l.follow = true
	if l.currentIdx >= 0 {
		l.cursor = l.currentIdx
		l.centerOn(l.currentIdx)
	} else {
		l.cursor = 0
		l.scroll = 0
	}
	l.invalidateView()
	return true
}

func (l *LyricsModel) visibleRows() int {
	return max(l.height, 1)
}

func (l *LyricsModel) maxScroll() int {
	return max(0, len(l.rows)-l.visibleRows())
}

func (l *LyricsModel) wrapLines() {
	l.rows = l.rows[:0]
	l.lineRows = make([]int, 0, len(l.lines)+1)
	width := l.width
	if l.synced && width >= 4 {
		// Leave room for the cursor marker without reflowing when selection moves.
		width -= 2
	}
	for i, line := range l.lines {
		l.lineRows = append(l.lineRows, len(l.rows))
		offset := 0
		for row := range strings.SplitSeq(ansi.Wrap(line.Text, width, ""), "\n") {
			start := strings.Index(line.Text[offset:], row)
			if start >= 0 {
				start += offset
				offset = start + len(row)
			}
			l.rows = append(l.rows, lyricRow{line: i, text: row, start: start})
		}
	}
	l.lineRows = append(l.lineRows, len(l.rows))
}

func (l *LyricsModel) centerOn(idx int) {
	if idx >= 0 && l.height > 0 {
		l.scroll = max(0, min(l.lineRows[idx]-l.visibleRows()/2, l.maxScroll()))
		l.ensureCursorVisible()
	}
}

func (l *LyricsModel) ensureCursorVisible() {
	if l.cursor < 0 {
		return
	}
	first, end := l.lineRows[l.cursor], l.lineRows[l.cursor+1]
	height := l.visibleRows()
	if first < l.scroll || end-first > height {
		l.scroll = first
	} else if end > l.scroll+height {
		l.scroll = end - height
	}
	l.scroll = max(0, min(l.scroll, l.maxScroll()))
}

// SetSize updates the panel dimensions (called on window resize).
func (l *LyricsModel) SetSize(w, h int) {
	if l.width == w && l.height == h {
		return
	}
	l.height = h
	if l.width != w {
		topLine := 0
		if l.scroll < len(l.rows) {
			topLine = l.rows[l.scroll].line
		}
		l.width = w
		l.wrapLines()
		l.scroll = l.lineRows[topLine]
	}
	l.scroll = min(l.scroll, l.maxScroll())
	if l.synced {
		if l.follow {
			l.centerOn(l.currentIdx)
		} else {
			l.ensureCursorVisible()
		}
	}
	l.invalidateView()
}

// Update handles j/k scroll/cursor input and Enter to seek when the lyrics
// panel is active.
func (l *LyricsModel) Update(msg tea.KeyPressMsg) tea.Cmd {
	if len(l.lines) == 0 {
		return nil
	}
	prevIdx, prevCursor, prevFollow, prevScroll := l.currentIdx, l.cursor, l.follow, l.scroll
	defer func() {
		if l.currentIdx != prevIdx || l.cursor != prevCursor || l.follow != prevFollow || l.scroll != prevScroll {
			l.invalidateView()
		}
	}()
	if l.synced {
		if l.cursor < 0 {
			l.cursor = max(0, l.currentIdx)
		}
		switch msg.String() {
		case "j", "down":
			first, end := l.lineRows[l.cursor], l.lineRows[l.cursor+1]
			if end-first > l.visibleRows() && l.scroll+l.visibleRows() < end {
				l.follow = false
				l.scroll = max(first, l.scroll+1)
				return nil
			}
			if l.cursor < len(l.lines)-1 {
				l.cursor++
			}
			l.follow = l.cursor == l.currentIdx
			l.ensureCursorVisible()
		case "k", "up":
			if first := l.lineRows[l.cursor]; l.scroll > first {
				l.follow = false
				l.scroll--
				return nil
			}
			if l.cursor > 0 {
				l.cursor--
			}
			l.follow = l.cursor == l.currentIdx
			l.ensureCursorVisible()
		case "g":
			l.cursor = 0
			l.follow = l.cursor == l.currentIdx
			l.scroll = 0
		case "G":
			l.cursor = len(l.lines) - 1
			l.follow = l.cursor == l.currentIdx
			l.ensureCursorVisible()
		case "enter":
			if l.cursor >= 0 && l.cursor < len(l.lines) {
				target := l.lines[l.cursor].Start
				l.follow = true
				l.currentIdx = l.cursor
				l.pos = target
				l.centerOn(l.cursor)
				return func() tea.Msg {
					return LyricsSeekMsg{Position: target}
				}
			}
		}
		return nil
	}

	maxScroll := l.maxScroll()
	switch msg.String() {
	case "j", "down":
		if l.scroll < maxScroll {
			l.scroll++
		}
	case "k", "up":
		if l.scroll > 0 {
			l.scroll--
		}
	case "g":
		l.scroll = 0
	case "G":
		l.scroll = maxScroll
	}
	return nil
}

// renderActiveRow highlights the timed words that overlap one wrapped row.
func (l *LyricsModel) renderActiveRow(row lyricRow, current, upcoming lipgloss.Style) string {
	words := l.lines[row.line].Words
	if len(words) == 0 || row.start < 0 {
		return current.Render(row.text)
	}
	var sb strings.Builder
	offset, end := 0, row.start+len(row.text)
	for _, word := range words {
		next := offset + len(word.Text)
		start, stop := max(offset, row.start), min(next, end)
		if start < stop {
			style := upcoming
			if word.Start <= l.pos {
				style = current
			}
			sb.WriteString(style.Render(row.text[start-row.start : stop-row.start]))
		}
		if next >= end {
			break
		}
		offset = next
	}
	return sb.String()
}

// View renders the lyrics panel as a newline-separated string.
func (l *LyricsModel) View() string {
	playingFg := styles.Playing.GetForeground()
	if l.cachedFg != styles.ColorFg || l.cachedPlayingFg != playingFg {
		l.cachedFg = styles.ColorFg
		l.cachedPlayingFg = playingFg
		l.cachedCurrentStyle = styles.Playing.Bold(true)
		l.viewDirty = true
	}
	if !l.viewDirty {
		return l.cachedView
	}

	muted := styles.QueueItemMuted
	normal := styles.QueueItem
	current := l.cachedCurrentStyle
	selected := styles.Selected

	var rendered string
	switch {
	case l.loading:
		rendered = "\n" + muted.Render("fetching lyrics…")
	case l.errMsg != "":
		rendered = "\n" + muted.Render("You cannot sing this song :(")
	case len(l.lines) == 0:
		rendered = "\n" + muted.Render("no lyrics found")
	default:
		end := min(l.scroll+l.visibleRows(), len(l.rows))
		var sb strings.Builder
		sb.Grow((end - l.scroll) * 48)

		for i := l.scroll; i < end; i++ {
			row := l.rows[i]
			switch {
			case !l.follow && l.synced && row.line == l.cursor && row.line != l.currentIdx:
				text := row.text
				if i == l.lineRows[row.line] && (l.width <= 0 || l.width >= 4) {
					if text == "" {
						text = "♪"
					}
					text = "▸ " + text
				}
				sb.WriteString(selected.Render(text))
			case row.line == l.currentIdx:
				sb.WriteString(l.renderActiveRow(row, current, normal))
			case l.synced && row.line < l.currentIdx:
				sb.WriteString(muted.Render(row.text))
			default:
				sb.WriteString(normal.Render(row.text))
			}
			sb.WriteByte('\n')
		}
		rendered = sb.String()
	}

	l.cachedView = rendered
	l.viewDirty = false
	return rendered
}
