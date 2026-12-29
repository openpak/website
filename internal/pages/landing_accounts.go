package pages

import (
	"context"
	"sync"
	"time"
)

const (
	accountCountTTL      = 5 * time.Minute
	accountCountRetryTTL = 30 * time.Second
)

// accountCountCache caches the active registered account total so landing page
// hits stay fast and never stampede the account directory.
type accountCountCache struct {
	mu         sync.Mutex
	count      int
	ok         bool
	at         time.Time
	refreshing bool
}

func (s *Server) registeredAccounts(ctx context.Context) (int, bool) {
	if s.AccountCount == nil {
		return 0, false
	}
	now := time.Now()
	s.accountCount.mu.Lock()
	if s.accountCount.ok && now.Sub(s.accountCount.at) < accountCountTTL {
		n := s.accountCount.count
		s.accountCount.mu.Unlock()
		return n, true
	}
	if s.accountCount.refreshing {
		n, ok := s.accountCount.count, s.accountCount.ok
		s.accountCount.mu.Unlock()
		return n, ok
	}
	s.accountCount.refreshing = true
	s.accountCount.mu.Unlock()

	n, err := s.AccountCount(ctx)

	s.accountCount.mu.Lock()
	defer s.accountCount.mu.Unlock()
	s.accountCount.refreshing = false
	if err != nil {
		if s.log != nil {
			s.log.Warn("registered account count", "err", err)
		}
		if s.accountCount.ok {
			s.accountCount.at = time.Now().Add(-accountCountTTL + accountCountRetryTTL)
			return s.accountCount.count, true
		}
		return 0, false
	}
	s.accountCount.count = n
	s.accountCount.ok = true
	s.accountCount.at = time.Now()
	return n, true
}
