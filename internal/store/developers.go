package store

import (
	"context"
	"github.com/jackc/pgx/v5"
	"maps"
	"slices"
)

func init() {
	migrations["0035_api_developers"] = `CREATE TABLE IF NOT EXISTS api_developers(account_id text PRIMARY KEY)`
}
func (s *PG) DeveloperIDs(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, "SELECT account_id FROM api_developers ORDER BY account_id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (s *PG) SetDeveloper(ctx context.Context, id string, grant bool) error {
	q := "DELETE FROM api_developers WHERE account_id=$1"
	if grant {
		q = "INSERT INTO api_developers(account_id) VALUES($1) ON CONFLICT DO NOTHING"
	}
	_, err := s.pool.Exec(ctx, q, id)
	return err
}
func (m *Memory) DeveloperIDs(context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Sorted(maps.Keys(m.developers)), nil
}
func (m *Memory) SetDeveloper(_ context.Context, id string, grant bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.developers == nil {
		m.developers = make(map[string]bool)
	}
	if grant {
		m.developers[id] = true
	} else {
		delete(m.developers, id)
	}
	return nil
}
