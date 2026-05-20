package ratelimit

import (
	"sync"
	"time"
)

const (
	windowDuration = time.Minute
	maxRequests    = 5
)

type userEntry struct {
	timestamps []time.Time
	rejected   int
}

// prune removes timestamps outside the rolling window. Must be called with lock held.
func (e *userEntry) prune(now time.Time) {
	cutoff := now.Add(-windowDuration)
	i := 0
	for i < len(e.timestamps) && e.timestamps[i].Before(cutoff) {
		i++
	}
	e.timestamps = e.timestamps[i:]
}

type UserStats struct {
	AcceptedCurrentWindow int `json:"accepted_current_window"`
	RejectedTotal         int `json:"rejected_total"`
}

type Store struct {
	mu      sync.Mutex
	entries map[string]*userEntry
}

func NewStore() *Store {
	return &Store{entries: make(map[string]*userEntry)}
}

// Record attempts to accept a request for the given user.
// Returns true if accepted (within limit), false if rate-limited.
func (s *Store) Record(userID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	e, ok := s.entries[userID]
	if !ok {
		e = &userEntry{}
		s.entries[userID] = e
	}

	e.prune(now)

	if len(e.timestamps) < maxRequests {
		e.timestamps = append(e.timestamps, now)
		return true
	}

	e.rejected++
	return false
}

// Stats returns a snapshot of per-user statistics.
func (s *Store) Stats() map[string]UserStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	result := make(map[string]UserStats, len(s.entries))
	for id, e := range s.entries {
		e.prune(now)
		result[id] = UserStats{
			AcceptedCurrentWindow: len(e.timestamps),
			RejectedTotal:         e.rejected,
		}
	}
	return result
}
