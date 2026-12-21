package pollerpack

import (
	"context"
	"fmt"
	"log/slog"

	"gncnms/internal/store"
)

// SyncResult lists the pack keys a Sync created, upgraded or skipped.
type SyncResult struct {
	Created, Upgraded, Skipped []string
}

// Sync writes the pack entries into the pollers table as builtin pollers. A
// missing key is created; a builtin with an older pack version is upgraded
// in place, keeping its id and enabled flag. A key held by a poller GNC made
// is skipped with a warning. Builtins whose key no pack has stay as they are.
func Sync(ctx context.Context, ps *store.Pollers, entries []Entry, log *slog.Logger) (SyncResult, error) {
	var res SyncResult
	list, err := ps.List(ctx)
	if err != nil {
		return res, err
	}
	have := make(map[string]store.Poller, len(list))
	for _, p := range list {
		have[p.Key] = p
	}
	for _, e := range entries {
		want := e.Poller()
		cur, ok := have[e.Key]
		switch {
		case !ok:
			if _, err := ps.Create(ctx, want); err != nil {
				return res, fmt.Errorf("create %s: %w", e.Key, err)
			}
			res.Created = append(res.Created, e.Key)
		case !cur.Builtin:
			log.Warn("poller pack key taken by a GNC poller", "key", e.Key, "poller_id", cur.ID)
			res.Skipped = append(res.Skipped, e.Key)
		case cur.PackVersion < e.Version:
			want.ID = cur.ID
			if _, err := ps.UpgradeBuiltin(ctx, want); err != nil {
				return res, fmt.Errorf("upgrade %s: %w", e.Key, err)
			}
			res.Upgraded = append(res.Upgraded, e.Key)
		}
	}
	return res, nil
}
