package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/boracomet/gocker/internal/core"
)

// AppHook is the address that publishes an app when somebody calls it. The address itself is not kept.
type AppHook struct {
	CreatedBy string
	CreatedAt int64
	UsedAt    int64 // 0 = never
}

// Hook returns the deploy address of an app, nil when it has none.
func (s *Store) Hook(ctx context.Context, appID string) (*AppHook, error) {
	var h AppHook
	err := s.DB.QueryRowContext(ctx, `SELECT created_by, created_at, used_at FROM app_hooks WHERE app_id=?`, appID).Scan(&h.CreatedBy, &h.CreatedAt, &h.UsedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

// SetHook gives an app a new deploy address. The one before stops working.
func (s *Store) SetHook(ctx context.Context, appID, hash, userID string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO app_hooks (app_id, token_hash, created_by, created_at) VALUES (?,?,?,?)
		ON CONFLICT (app_id) DO UPDATE SET token_hash=excluded.token_hash, created_by=excluded.created_by, created_at=excluded.created_at, used_at=0`, appID, hash, userID, core.Now())
	return err
}

// DropHook takes the deploy address of an app away and tells whether there was one.
func (s *Store) DropHook(ctx context.Context, appID string) (bool, error) {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM app_hooks WHERE app_id=?`, appID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// HookApp returns the app whose deploy address has this hash, or core.ErrNotFound.
func (s *Store) HookApp(ctx context.Context, hash string) (appID string, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT app_id FROM app_hooks WHERE token_hash=?`, hash).Scan(&appID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", core.ErrNotFound
	}
	return appID, err
}

// HookUsed notes that a deploy address was called just now.
func (s *Store) HookUsed(ctx context.Context, appID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE app_hooks SET used_at=? WHERE app_id=?`, core.Now(), appID)
	return err
}
