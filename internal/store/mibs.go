package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Mib is an uploaded MIB module. Source is never sent to clients.
type Mib struct {
	ID         int64     `json:"id" db:"id"`
	Module     string    `json:"module" db:"module"`
	Filename   string    `json:"filename" db:"filename"`
	Source     string    `json:"-" db:"source"`
	Size       int       `json:"size" db:"size"`
	UploadedBy *int64    `json:"uploaded_by" db:"uploaded_by"`
	UploadedAt time.Time `json:"uploaded_at" db:"uploaded_at"`
}

// Mibs is the uploaded MIB repository (platform staff only).
type Mibs struct{ pool *pgxpool.Pool }

const mibCols = "id, module, filename, octet_length(source) AS size, uploaded_by, uploaded_at"

// Add stores a module; a duplicate module name is ErrConflict and a source
// over 2 MiB is ErrInvalid.
func (r *Mibs) Add(ctx context.Context, m Mib) (Mib, error) {
	out, err := one[Mib](r.pool.Query(ctx, `INSERT INTO mibs(module, filename, source, uploaded_by)
		VALUES($1,$2,$3,$4) RETURNING `+mibCols, m.Module, m.Filename, m.Source, m.UploadedBy))
	return out, invalidOnCheck(conflict(fkMissing(err)))
}

// List returns the modules without their source.
func (r *Mibs) List(ctx context.Context) ([]Mib, error) {
	return many[Mib](r.pool.Query(ctx, "SELECT "+mibCols+" FROM mibs ORDER BY module"))
}

// Sources maps module name to source text (MIB index builder only).
func (r *Mibs) Sources(ctx context.Context) (map[string]string, error) {
	rows, err := r.pool.Query(ctx, "SELECT module, source FROM mibs")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var mod, src string
		if err := rows.Scan(&mod, &src); err != nil {
			return nil, err
		}
		out[mod] = src
	}
	return out, rows.Err()
}

// Delete removes a module.
func (r *Mibs) Delete(ctx context.Context, id int64) error {
	tag, err := r.pool.Exec(ctx, "DELETE FROM mibs WHERE id=$1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
