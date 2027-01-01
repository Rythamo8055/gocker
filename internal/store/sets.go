package store

import (
	"context"
	"database/sql"
	"slices"

	"github.com/boracomet/gocker/internal/core"
)

// A set holds variables that belong together, such as those of a mail service, under a name. It is written once and then
// connected to apps, environments and projects. Its variables lie in group_env like those of a project, under its ID.

// EnvSet is one of them, without the values.
type EnvSet struct {
	ID        string
	Name      string
	UpdatedAt int64
	Keys      []string
	Uses      []string // the IDs of the apps, environments and projects it is connected to
}

// EnvSets returns all sets by name, or only those connected to one of these places.
func (s *Store) EnvSets(ctx context.Context, places ...string) ([]EnvSet, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, updated_at FROM env_sets ORDER BY name, id`)
	all, err := collect(rows, err, func(r scanner) (v EnvSet, err error) { return v, r.Scan(&v.ID, &v.Name, &v.UpdatedAt) })
	if err != nil || len(all) == 0 {
		return all, err
	}
	at := map[string]int{}
	for i, v := range all {
		at[v.ID], all[i].Keys, all[i].Uses = i, []string{}, []string{}
	}
	pairs := func(query string, add func(v *EnvSet, other string)) error {
		rows, err := s.DB.QueryContext(ctx, query)
		list, err := collect(rows, err, func(r scanner) (p [2]string, err error) { return p, r.Scan(&p[0], &p[1]) })
		for _, p := range list {
			if i, ok := at[p[0]]; ok {
				add(&all[i], p[1])
			}
		}
		return err
	}
	if err := pairs(`SELECT owner, key FROM group_env WHERE owner IN (SELECT id FROM env_sets) ORDER BY key`, func(v *EnvSet, key string) { v.Keys = append(v.Keys, key) }); err != nil {
		return nil, err
	}
	if err := pairs(`SELECT set_id, owner FROM env_set_uses ORDER BY owner`, func(v *EnvSet, id string) { v.Uses = append(v.Uses, id) }); err != nil {
		return nil, err
	}
	if len(places) == 0 {
		return all, nil
	}
	return slices.DeleteFunc(all, func(v EnvSet) bool {
		return !slices.ContainsFunc(v.Uses, func(id string) bool { return slices.Contains(places, id) })
	}), nil
}

// SaveEnvSet adds a set or renames it, says where it is used, and replaces its variables unless env is nil.
func (s *Store) SaveEnvSet(ctx context.Context, id, name string, env []core.EnvVar, uses []string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO env_sets (id, name, updated_at) VALUES (?,?,?)
			ON CONFLICT (id) DO UPDATE SET name=excluded.name, updated_at=excluded.updated_at`, id, name, core.Now())
		if err == nil && env != nil {
			err = s.putGroupEnv(ctx, tx, id, env)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, `DELETE FROM env_set_uses WHERE set_id=?`, id)
		}
		for _, place := range uses {
			if err == nil {
				_, err = tx.ExecContext(ctx, `INSERT INTO env_set_uses (set_id, owner) VALUES (?,?)`, id, place)
			}
		}
		return err
	})
}

// DeleteEnvSet removes a set. It returns false while it is connected to something.
func (s *Store) DeleteEnvSet(ctx context.Context, id string) (gone bool, err error) {
	err = s.Tx(ctx, func(tx *sql.Tx) error {
		var used bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM env_set_uses WHERE set_id=?)`, id).Scan(&used); err != nil || used {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM group_env WHERE owner=?`, id); err != nil {
			return err
		}
		gone = true
		_, err := tx.ExecContext(ctx, `DELETE FROM env_sets WHERE id=?`, id)
		return err
	})
	return gone, err
}

// UseEnvSet connects a set to an app, an environment or a project, or takes it away from there.
func (s *Store) UseEnvSet(ctx context.Context, set, place string, on bool) error {
	q := `DELETE FROM env_set_uses WHERE set_id=? AND owner=?`
	if on {
		q = `INSERT INTO env_set_uses (set_id, owner) VALUES (?,?) ON CONFLICT (owner, set_id) DO NOTHING`
	}
	_, err := s.DB.ExecContext(ctx, q, set, place)
	return err
}

// CopyEnvSets connects everything that is connected to one app to another one too.
func (s *Store) CopyEnvSets(ctx context.Context, from, to string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO env_set_uses (set_id, owner) SELECT set_id, ? FROM env_set_uses WHERE owner=?`, to, from)
	return err
}

// setEnv returns the variables of the sets connected to one place. When two have the same one, the first by name wins.
func (s *Store) setEnv(ctx context.Context, place string) ([]core.EnvVar, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT e.owner, e.key, e.value_enc, e.secret, e.build FROM env_set_uses u JOIN env_sets s ON s.id=u.set_id
		JOIN group_env e ON e.owner=s.id WHERE u.owner=? ORDER BY s.name, s.id, e.key`, place)
	all, err := collect(rows, err, func(r scanner) (v core.EnvVar, err error) {
		var owner, sealed string
		if err = r.Scan(&owner, &v.Key, &sealed, &v.Secret, &v.Build); err == nil {
			v.Value, err = s.Box.Open(groupScope(owner, v.Key), sealed)
		}
		return v, err
	})
	return under(nil, all), err
}

// SetEnvOf returns what the sets connected to an app itself give it.
func (s *Store) SetEnvOf(ctx context.Context, app core.App) ([]core.EnvVar, error) {
	return s.setEnv(ctx, app.ID)
}
