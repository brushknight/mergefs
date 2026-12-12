package app

import "context"

// Drain runs queued jobs one by one until none is left (tests).
func (s *Service) Drain(ctx context.Context) int {
	n := 0
	for {
		j, ok, err := s.store.NextJob(ctx)
		if err != nil || !ok {
			return n
		}
		s.runOne(ctx, j)
		n++
	}
}

// ScanAll runs a full scan now (tests).
func (s *Service) ScanAll(ctx context.Context) error { return s.fullScan(ctx, false) }

// ScanTouched looks at the watcher's changes now (tests).
func (s *Service) ScanTouched(ctx context.Context) { s.processTouched(ctx) }
