package server

import (
	"io"
	"strconv"
	"sync"

	"localcomm/internal/proto"
)

// seenSet is a bounded set of recently processed message ids, used to stop
// clips from looping between devices.
type seenSet struct {
	mu    sync.Mutex
	order []string
	set   map[string]struct{}
	max   int
}

func newSeenSet(max int) *seenSet {
	if max <= 0 {
		max = 1024
	}
	return &seenSet{set: make(map[string]struct{}, max), max: max}
}

func (s *seenSet) has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.set[id]
	return ok
}

func (s *seenSet) add(id string) {
	if id == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.set[id]; ok {
		return
	}
	s.set[id] = struct{}{}
	s.order = append(s.order, id)
	if len(s.order) > s.max {
		old := s.order[0]
		s.order = s.order[1:]
		delete(s.set, old)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func readMessage(r io.Reader) (proto.Message, error) { return proto.ReadMessage(r) }

func writeFrame(w io.Writer, b []byte) error { return proto.WriteFrame(w, b) }
