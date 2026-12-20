package content

import (
	"context"
	"log/slog"
	"time"
)

// DefaultSchedulerInterval is the 30-second tick interval for publishing scheduled content.
const DefaultSchedulerInterval = 30 * time.Second

// PublishDueScheduled transitions any scheduled posts/pages whose published_at <= now to published.
func (s *Service) PublishDueScheduled(ctx context.Context, now time.Time) (int, error) {
	count, err := s.store.PublishDueScheduledContents(ctx, now.UTC())
	if err != nil {
		return 0, err
	}
	if count > 0 {
		s.notifyChange()
	}
	return count, nil
}

// StartScheduler launches a background goroutine that ticks every interval (default 30s)
// to publish due scheduled content until ctx is canceled.
func (s *Service) StartScheduler(ctx context.Context, interval time.Duration, logger *slog.Logger) {
	if interval <= 0 {
		interval = DefaultSchedulerInterval
	}
	if logger == nil {
		logger = slog.Default()
	}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				count, err := s.PublishDueScheduled(ctx, now.UTC())
				if err != nil {
					logger.Error("scheduled publish tick failed", "error", err)
					continue
				}
				if count > 0 {
					logger.Info("published scheduled content", "count", count)
				}
			}
		}
	}()
}
