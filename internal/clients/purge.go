package clients

import (
	"context"
	"log/slog"
	"time"

	"gncnms/internal/store"
)

// RunPurge deletes client rows last seen more than retention ago, at start and
// then every interval, until ctx is cancelled.
func RunPurge(ctx context.Context, st *store.Store, retention, every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		switch n, err := st.Clients.Purge(ctx, time.Now().Add(-retention)); {
		case err != nil && ctx.Err() == nil:
			log.Warn("clients: purge", "err", err)
		case n > 0:
			log.Info("clients: purged old rows", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
