package browserless

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Seeking restarts the loopback stream at ?start_seg=N, so without a cache
// every seek pays a fresh CDN round trip plus CDM decryption for the target
// segment before GStreamer hears a byte. segmentCache keeps decrypted
// segments for a stream so seeks back into played audio, and forward into
// read-ahead audio, start from memory.

// maxSegCacheBytes bounds one stream's decrypted segment cache. About 256 kbps
// AAC is ~320 KiB per 10 s segment, so this holds a whole typical track.
const maxSegCacheBytes = 16 << 20

// segReadAhead is how many segments past the one being served are fetched into
// the cache, so a +10 s seek usually lands on a segment already decrypted.
const segReadAhead = 2

// segFetchTimeout bounds one background segment fetch.
const segFetchTimeout = 20 * time.Second

var errStreamReleased = errors.New("stream released")

type segFetch struct {
	done  chan struct{}
	data  []byte
	stage string
	err   error
}

type segmentCache struct {
	mu       sync.Mutex
	data     map[int][]byte
	bytes    int
	inflight map[int]*segFetch
	released bool
}

func (c *segmentCache) lookup(idx int) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.data[idx]
	return d, ok
}

// storeLocked keeps data for idx, evicting the segments farthest from idx
// while the cache is over budget. Caller holds c.mu.
func (c *segmentCache) storeLocked(idx int, data []byte) {
	if c.released || len(data) == 0 || len(data) > maxSegCacheBytes {
		return
	}
	if c.data == nil {
		c.data = make(map[int][]byte)
	}
	if old, ok := c.data[idx]; ok {
		c.bytes -= len(old)
	}
	c.data[idx] = data
	c.bytes += len(data)
	for c.bytes > maxSegCacheBytes {
		far, farDist := -1, -1
		for k := range c.data {
			if k == idx {
				continue
			}
			d := k - idx
			if d < 0 {
				d = -d
			}
			if d > farDist {
				far, farDist = k, d
			}
		}
		if far < 0 {
			return
		}
		c.bytes -= len(c.data[far])
		delete(c.data, far)
	}
}

func (c *segmentCache) release() {
	c.mu.Lock()
	c.released = true
	c.data = nil
	c.bytes = 0
	c.mu.Unlock()
}

// cachedSegment returns decrypted segment idx (idx > 0) of st, from the cache
// or by fetching it. The fetch runs detached from ctx, so a request that is
// cancelled by a seek still leaves the segment cached for the next request;
// concurrent callers for the same segment share one fetch. The returned slice
// is shared and must not be modified or pooled.
func (s *StreamServer) cachedSegment(ctx context.Context, st *trackStream, idx int) ([]byte, string, error) {
	c := &st.segCache
	c.mu.Lock()
	if d, ok := c.data[idx]; ok {
		c.mu.Unlock()
		return d, "", nil
	}
	if c.released {
		c.mu.Unlock()
		return nil, "fetch", errStreamReleased
	}
	f, ok := c.inflight[idx]
	if !ok {
		f = s.startSegmentFetch(st, idx)
		if f == nil {
			c.mu.Unlock()
			return nil, "fetch", errStreamReleased
		}
	}
	c.mu.Unlock()

	select {
	case <-f.done:
		return f.data, f.stage, f.err
	case <-ctx.Done():
		return nil, "fetch", ctx.Err()
	}
}

// prefetchSegment starts fetching segment idx into the cache when it is
// neither cached nor already being fetched.
func (s *StreamServer) prefetchSegment(st *trackStream, idx int) {
	if idx <= 0 || idx >= len(st.segments) {
		return
	}
	c := &st.segCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.released {
		return
	}
	if _, ok := c.data[idx]; ok {
		return
	}
	if _, ok := c.inflight[idx]; ok {
		return
	}
	s.startSegmentFetch(st, idx)
}

// startSegmentFetch launches a background fetch of segment idx. Caller holds
// st.segCache.mu. The fetch counts as an active reader so the stream (and its
// CDM session) is not evicted mid-fetch. Returns nil when the server closed.
func (s *StreamServer) startSegmentFetch(st *trackStream, idx int) *segFetch {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	st.activeReaders++
	s.bgWg.Add(1)
	baseCtx := s.closeCtx
	s.mu.Unlock()
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	c := &st.segCache
	f := &segFetch{done: make(chan struct{})}
	if c.inflight == nil {
		c.inflight = make(map[int]*segFetch)
	}
	c.inflight[idx] = f

	go func() {
		defer func() {
			s.mu.Lock()
			st.activeReaders--
			ev := s.collectEvictableStreamsLocked(time.Now())
			s.mu.Unlock()
			s.releaseStreams(ev)
			s.bgWg.Done()
		}()
		ctx, cancel := context.WithTimeout(baseCtx, segFetchTimeout)
		defer cancel()
		data, stage, err := s.fetchAndDecryptSegmentInto(ctx, s.upstreamClient(), st, st.segments[idx], nil)

		c.mu.Lock()
		delete(c.inflight, idx)
		if err == nil {
			c.storeLocked(idx, data)
		}
		c.mu.Unlock()
		f.data, f.stage, f.err = data, stage, err
		close(f.done)
	}()
	return f
}
