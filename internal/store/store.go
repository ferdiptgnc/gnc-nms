package store

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"gncnms/internal/secret"
)

// Store groups the repositories.
type Store struct {
	pool        *pgxpool.Pool
	Tenants     *Tenants
	Users       *Users
	Credentials *Credentials
	Devices     *Devices
	Ports       *Ports
	Sensors     *Sensors
	Events      *Events
	Discovery   *DiscoveryJobs
	Rules       *Rules
	Alerts      *Alerts
	Channels    *Channels
	Audit       *Audit
	Pollers     *Pollers
	Mibs        *Mibs

	APICredentials *APICredentials
	Clients        *Clients
	MapLayouts     *MapLayouts
	Periods        *Periods
	Monitor        *Monitor
	Forecasts      *Forecasts
	Neighbors      *Neighbors
}

// New builds a Store. box encrypts secrets at rest.
func New(pool *pgxpool.Pool, box *secret.Box) *Store {
	s := &Store{pool: pool}
	s.Tenants = &Tenants{pool: pool}
	s.Users = &Users{pool: pool}
	s.Credentials = &Credentials{pool: pool, box: box}
	s.Devices = &Devices{pool: pool}
	s.Ports = &Ports{pool: pool}
	s.Sensors = &Sensors{pool: pool}
	s.Events = &Events{pool: pool}
	s.Discovery = &DiscoveryJobs{pool: pool}
	s.Rules = &Rules{pool: pool}
	s.Alerts = &Alerts{pool: pool}
	s.Channels = &Channels{pool: pool, box: box}
	s.Audit = &Audit{pool: pool}
	s.Pollers = &Pollers{pool: pool}
	s.Mibs = &Mibs{pool: pool}
	s.APICredentials = &APICredentials{pool: pool, box: box}
	s.Clients = &Clients{pool: pool}
	s.MapLayouts = &MapLayouts{pool: pool}
	s.Periods = &Periods{pool: pool}
	s.Monitor = &Monitor{pool: pool}
	s.Forecasts = &Forecasts{pool: pool}
	s.Neighbors = &Neighbors{pool: pool}
	return s
}

// Pool exposes the underlying pool (tests, transactions in other packages).
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// conflict maps a PostgreSQL unique violation to ErrConflict.
func conflict(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return ErrConflict
	}
	return err
}

// invalidOnCheck maps a PostgreSQL check violation to ErrInvalid.
func invalidOnCheck(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23514" {
		return ErrInvalid
	}
	return err
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func one[T any](rows pgx.Rows, err error) (T, error) {
	var zero T
	if err != nil {
		return zero, err
	}
	v, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByNameLax[T])
	return v, notFound(err)
}

func many[T any](rows pgx.Rows, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[T])
	if out == nil {
		out = []T{}
	}
	return out, err
}
