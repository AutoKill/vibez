package browserless

import (
	"fmt"
	"strconv"
	"time"
)

// A seek restarts the loopback stream at a segment boundary. To land on the
// requested time rather than the start of its ~10 s segment, the stream URL
// also carries skip_ms: how far into that first segment playback begins. The
// server drops the audio frames before that point.

// adtsSampleRates maps an ADTS sampling_frequency_index to Hz.
var adtsSampleRates = [13]int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// skipADTS drops whole ADTS frames from the start of data until the next
// frame would begin at or after skip. Each frame carries 1024 samples at the
// header's rate (the core rate for HE-AAC). Malformed data is returned as is.
func skipADTS(data []byte, skip time.Duration) []byte {
	if skip <= 0 {
		return data
	}
	var elapsed time.Duration
	off := 0
	for off+7 <= len(data) {
		h := data[off:]
		if h[0] != 0xff || h[1]&0xf6 != 0xf0 {
			return data[off:]
		}
		rateIdx := int((h[2] >> 2) & 0x0f)
		frameLen := int(h[3]&0x03)<<11 | int(h[4])<<3 | int(h[5]>>5)
		if rateIdx >= len(adtsSampleRates) || frameLen < 7 || off+frameLen > len(data) {
			return data[off:]
		}
		frameDur := time.Duration(1024 * int64(time.Second) / int64(adtsSampleRates[rateIdx]))
		if elapsed+frameDur > skip {
			break
		}
		elapsed += frameDur
		off += frameLen
	}
	return data[off:]
}

// skipMP3 drops the proportional share of an MP3 byte-range segment that
// plays before skip, then moves to the next frame sync so the decoder starts
// on a whole frame. segDur is the segment's estimated duration.
func skipMP3(data []byte, skip time.Duration, segDur time.Duration) []byte {
	if skip <= 0 || segDur <= 0 || len(data) == 0 {
		return data
	}
	off := int(int64(len(data)) * int64(min(skip, segDur)) / int64(segDur))
	for ; off+4 <= len(data); off++ {
		h := data[off:]
		if h[0] != 0xff || h[1]&0xe0 != 0xe0 {
			continue
		}
		version := (h[1] >> 3) & 3
		layer := (h[1] >> 1) & 3
		brIdx := h[2] >> 4
		srIdx := (h[2] >> 2) & 3
		if version != 1 && layer == 1 && brIdx != 0 && brIdx != 15 && srIdx != 3 {
			return data[off:]
		}
	}
	return data
}

// trimSegmentStart drops the part of a stream's first served segment that
// plays before skip.
func trimSegmentStart(st *trackStream, segIdx int, data []byte, skip time.Duration) []byte {
	if skip <= 0 {
		return data
	}
	if !st.raw {
		return skipADTS(data, skip)
	}
	// Segment 0 of an upload starts with any ID3 tag, where a proportional
	// cut is meaningless; uploads seek to segment starts there.
	if st.rawFormat.seekable && segIdx > 0 && st.rawFormat.contentType == "audio/mpeg" {
		dur := time.Duration(st.segments[segIdx].duration * float64(time.Second))
		return skipMP3(data, skip, dur)
	}
	return data
}

// parseSkip reads the skip_ms query value, bounded to the segment's length.
func parseSkip(raw string, segDurSec float64) time.Duration {
	if raw == "" {
		return 0
	}
	ms, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || ms <= 0 {
		return 0
	}
	skip := time.Duration(ms) * time.Millisecond
	return min(skip, time.Duration(segDurSec*float64(time.Second)))
}

// SeekURI returns the loopback URI that starts streamURL's stream at target,
// and the position playback lands on. For uploads, which can only be cut at
// segment starts in segment 0, that may be earlier than target.
func (s *StreamServer) SeekURI(streamURL string, target time.Duration) (string, time.Duration, bool) {
	streamID := streamIDFromURL(streamURL)
	startSeg, segOffset, ok := s.SeekTarget(streamID, target)
	if !ok {
		return "", 0, false
	}
	skip := max(target-segOffset, 0)
	s.mu.RLock()
	st := s.streams[streamID]
	exact := st != nil && (!st.raw || (startSeg > 0 && st.rawFormat.contentType == "audio/mpeg"))
	s.mu.RUnlock()
	skipMs := skip.Milliseconds()
	if !exact || skipMs <= 0 {
		return fmt.Sprintf("%s?start_seg=%d", streamURL, startSeg), segOffset, true
	}
	return fmt.Sprintf("%s?start_seg=%d&skip_ms=%d", streamURL, startSeg, skipMs),
		segOffset + time.Duration(skipMs)*time.Millisecond, true
}
