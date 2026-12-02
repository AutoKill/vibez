package art

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi/kitty"
)

// MaxKittyImageID is the largest image ID KittyPlaceholders can encode: the ID
// travels in a 24-bit truecolor foreground.
const MaxKittyImageID = 0xFFFFFF

// SupportsKittyGraphics reports whether the terminal can show the cover as a
// real image through the kitty graphics protocol with Unicode placeholders.
// kitty and Ghostty implement placeholders; other terminals keep the
// character-cell renderers. Multiplexers are skipped because they need
// passthrough configuration we cannot detect. VIBEZ_KITTY_GRAPHICS=0 opts out
// and =1 forces it on.
func SupportsKittyGraphics() bool {
	return supportsKittyGraphics(os.Getenv)
}

func supportsKittyGraphics(getenv func(string) string) bool {
	switch strings.ToLower(getenv("VIBEZ_KITTY_GRAPHICS")) {
	case "0", "false", "no", "off":
		return false
	case "1", "true", "yes", "on":
		return true
	}
	if getenv("TMUX") != "" || getenv("STY") != "" || strings.HasPrefix(getenv("TERM"), "screen") {
		return false
	}
	term := getenv("TERM")
	prog := strings.ToLower(getenv("TERM_PROGRAM"))
	return term == "xterm-kitty" || getenv("KITTY_WINDOW_ID") != "" ||
		term == "xterm-ghostty" || prog == "ghostty"
}

// KittyTransmit returns the escape sequence that uploads img under id and
// creates a virtual placement scaled to size cells, which the placeholder
// cells from KittyPlaceholders then display. Responses are suppressed (q=2)
// so nothing leaks into the input stream.
func KittyTransmit(img image.Image, id uint32, size Size) string {
	if img == nil || id == 0 || id > MaxKittyImageID || size.Width <= 0 || size.Height <= 0 {
		return ""
	}
	var pngBuf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&pngBuf, img); err != nil {
		return ""
	}
	payload := base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	var sb strings.Builder
	sb.Grow(len(payload) + len(payload)/kitty.MaxChunkSize*16 + 96)
	first := true
	for first || len(payload) > 0 {
		chunk := payload
		if len(chunk) > kitty.MaxChunkSize {
			chunk = chunk[:kitty.MaxChunkSize]
		}
		payload = payload[len(chunk):]
		more := "0"
		if len(payload) > 0 {
			more = "1"
		}
		sb.WriteString("\x1b_G")
		if first {
			sb.WriteString("a=T,U=1,f=100,q=2,i=")
			sb.WriteString(strconv.FormatUint(uint64(id), 10))
			sb.WriteString(",c=")
			sb.WriteString(strconv.Itoa(size.Width))
			sb.WriteString(",r=")
			sb.WriteString(strconv.Itoa(size.Height))
			sb.WriteString(",")
			first = false
		}
		sb.WriteString("m=")
		sb.WriteString(more)
		sb.WriteByte(';')
		sb.WriteString(chunk)
		sb.WriteString("\x1b\\")
	}
	return sb.String()
}

// KittyDelete returns the escape sequence that frees image id and its
// placements in the terminal.
func KittyDelete(id uint32) string {
	if id == 0 {
		return ""
	}
	return "\x1b_Ga=d,d=I,q=2,i=" + strconv.FormatUint(uint64(id), 10) + "\x1b\\"
}

// KittyPlaceholders returns size.Height strings of size.Width placeholder
// cells that show image id. Every cell carries its own row and column
// diacritics, so the image survives being clipped or overdrawn in part.
func KittyPlaceholders(id uint32, size Size) []string {
	if id == 0 || id > MaxKittyImageID || size.Width <= 0 || size.Height <= 0 {
		return nil
	}
	if size.Width > 256 || size.Height > 256 {
		return nil // beyond the diacritic table
	}
	sgr := "\x1b[38;2;" + strconv.FormatUint(uint64(id>>16&0xff), 10) + ";" +
		strconv.FormatUint(uint64(id>>8&0xff), 10) + ";" +
		strconv.FormatUint(uint64(id&0xff), 10) + "m"
	lines := make([]string, size.Height)
	var sb strings.Builder
	for row := range size.Height {
		sb.Reset()
		sb.Grow(len(sgr) + size.Width*12 + 4)
		sb.WriteString(sgr)
		rowMark := kitty.Diacritic(row)
		for col := range size.Width {
			sb.WriteRune(kitty.Placeholder)
			sb.WriteRune(rowMark)
			sb.WriteRune(kitty.Diacritic(col))
		}
		sb.WriteString("\x1b[m")
		lines[row] = sb.String()
	}
	return lines
}
