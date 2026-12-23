package main

import (
	"fmt"
	"strings"
	"time"
)

// dbRateLimiter enforces a per-service token bucket on INFO/DEBUG lines shipped
// to the Postgres logs database. WARN, ERROR, and [ANOMALY] lines always pass
// through untouched. Dropped counts are emitted once per summaryInterval as a
// single synthetic WARN line per affected service.
type dbRateLimiter struct {
	rate            float64 // tokens/sec for info/debug lines (<=0 disables)
	burst           float64
	summaryInterval time.Duration
	services        map[string]*svcBucket
}

type svcBucket struct {
	tokens      float64
	lastRefill  time.Time
	dropped     int64
	lastSummary time.Time
}

func newDBRateLimiter(ratePerSec int) *dbRateLimiter {
	if ratePerSec <= 0 {
		return nil
	}
	r := float64(ratePerSec)
	b := r * 10
	if b < 100 {
		b = 100
	}
	return &dbRateLimiter{
		rate:            r,
		burst:           b,
		summaryInterval: 60 * time.Second,
		services:        make(map[string]*svcBucket),
	}
}

func isProtectedLine(e entry) bool {
	return e.Level >= levelWarn || strings.Contains(e.Msg, "[ANOMALY]")
}

// filter returns the subset of batch allowed into the database, appending
// periodic WARN summary lines for services that had info/debug lines shed.
func (l *dbRateLimiter) filter(batch []entry, now time.Time) []entry {
	if l == nil || len(batch) == 0 {
		return batch
	}
	out := make([]entry, 0, len(batch))
	for _, e := range batch {
		if isProtectedLine(e) {
			out = append(out, e)
			continue
		}
		b := l.services[e.Service]
		if b == nil {
			b = &svcBucket{tokens: l.burst, lastRefill: now, lastSummary: now}
			l.services[e.Service] = b
		} else {
			elapsed := now.Sub(b.lastRefill).Seconds()
			if elapsed > 0 {
				b.tokens += elapsed * l.rate
				if b.tokens > l.burst {
					b.tokens = l.burst
				}
				b.lastRefill = now
			}
		}
		if b.tokens >= 1 {
			b.tokens--
			out = append(out, e)
		} else {
			b.dropped++
		}
	}
	for svc, b := range l.services {
		if b.dropped > 0 && now.Sub(b.lastSummary) >= l.summaryInterval {
			out = append(out, entry{
				TS:      now.UTC(),
				Service: svc,
				Level:   levelWarn,
				Msg: fmt.Sprintf("[openpak-logd] rate-limited %d info/debug lines in the last %ds for DB ingest (kept in day file up to daily cap)",
					b.dropped, int(now.Sub(b.lastSummary).Seconds())),
			})
			b.dropped = 0
			b.lastSummary = now
		}
	}
	return out
}
