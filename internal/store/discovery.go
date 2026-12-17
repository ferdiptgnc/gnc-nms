package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DiscoveryJob is one subnet scan request.
type DiscoveryJob struct {
	ID            int64      `json:"id" db:"id"`
	TenantID      int64      `json:"tenant_id" db:"tenant_id"`
	CIDR          string     `json:"cidr" db:"cidr"`
	CredentialIDs []int64    `json:"credential_ids" db:"credential_ids"`
	Status        string     `json:"status" db:"status"` // pending | running | done | failed
	Found         int        `json:"found" db:"found"`
	Created       int        `json:"created" db:"created"`
	Error         string     `json:"error" db:"error"`
	CreatedAt     time.Time  `json:"created_at" db:"created_at"`
	FinishedAt    *time.Time `json:"finished_at" db:"finished_at"`
}

// DiscoveryJobs is the discovery job repository.
type DiscoveryJobs struct{ pool *pgxpool.Pool }

const jobCols = "id, tenant_id, cidr, credential_ids, status, found, created, error, created_at, finished_at"

// Create stores a pending job. Every credential must belong to the job's tenant.
func (r *DiscoveryJobs) Create(ctx context.Context, sc Scope, j DiscoveryJob) (DiscoveryJob, error) {
	if !sc.Allows(j.TenantID) {
		return DiscoveryJob{}, ErrNotFound
	}
	j.CIDR = strings.TrimSpace(j.CIDR)
	if j.CIDR == "" {
		return DiscoveryJob{}, ErrInvalid
	}
	if j.CredentialIDs == nil {
		j.CredentialIDs = []int64{}
	}
	var n int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM snmp_credentials WHERE id = ANY($1) AND tenant_id=$2",
		j.CredentialIDs, j.TenantID).Scan(&n); err != nil {
		return DiscoveryJob{}, err
	}
	if n != len(j.CredentialIDs) {
		return DiscoveryJob{}, ErrInvalid
	}
	return one[DiscoveryJob](r.pool.Query(ctx, "INSERT INTO discovery_jobs(tenant_id, cidr, credential_ids) VALUES($1,$2,$3) RETURNING "+jobCols,
		j.TenantID, j.CIDR, j.CredentialIDs))
}

// Get returns a job inside the scope.
func (r *DiscoveryJobs) Get(ctx context.Context, sc Scope, id int64) (DiscoveryJob, error) {
	all, ids := sc.args()
	return one[DiscoveryJob](r.pool.Query(ctx, "SELECT "+jobCols+" FROM discovery_jobs WHERE id=$1 AND ($2::bool OR tenant_id = ANY($3))", id, all, ids))
}

// List returns the newest jobs inside the scope.
func (r *DiscoveryJobs) List(ctx context.Context, sc Scope, limit int) ([]DiscoveryJob, error) {
	all, ids := sc.args()
	return many[DiscoveryJob](r.pool.Query(ctx, "SELECT "+jobCols+" FROM discovery_jobs WHERE ($1::bool OR tenant_id = ANY($2)) ORDER BY id DESC LIMIT $3", all, ids, limit))
}

// Start marks a job running (system writer).
func (r *DiscoveryJobs) Start(ctx context.Context, id int64) error {
	_, err := r.pool.Exec(ctx, "UPDATE discovery_jobs SET status='running', error='', finished_at=NULL WHERE id=$1", id)
	return err
}

// Finish records the result (system writer). A non-empty errMsg marks it failed.
func (r *DiscoveryJobs) Finish(ctx context.Context, id int64, found, created int, errMsg string) error {
	status := "done"
	if errMsg != "" {
		status = "failed"
	}
	_, err := r.pool.Exec(ctx, "UPDATE discovery_jobs SET status=$2, found=$3, created=$4, error=$5, finished_at=now() WHERE id=$1",
		id, status, found, created, errMsg)
	return err
}
