package hetzneracct

import "sync"

const maxReadIssueChars = 500

// ReadIssue records one resource category or pricing call that failed during a live read.
type ReadIssue struct {
	Source  string
	Message string
}

type readIssueSet struct {
	mu   sync.Mutex
	list []ReadIssue
}

func (s *readIssueSet) add(source string, err error) {
	if err == nil {
		return
	}
	msg := err.Error()
	if len(msg) > maxReadIssueChars {
		msg = msg[:maxReadIssueChars] + "…"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, is := range s.list {
		if is.Source == source {
			return
		}
	}
	s.list = append(s.list, ReadIssue{Source: source, Message: msg})
}

func (s *readIssueSet) snapshot() []ReadIssue {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.list) == 0 {
		return nil
	}
	out := make([]ReadIssue, len(s.list))
	copy(out, s.list)
	return out
}
