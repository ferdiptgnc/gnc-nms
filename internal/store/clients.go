package store

import "github.com/jackc/pgx/v5/pgxpool"

// Clients is the repository of connected clients seen on devices.
type Clients struct{ pool *pgxpool.Pool }
