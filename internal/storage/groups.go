package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type Group struct {
	ID, Name, Icon string
	Hidden         bool
	Order          int64
}

func (s *Store) CreateGroup(ctx context.Context, name, icon string) (Group, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return Group{}, err
	}
	g := Group{ID: id.String(), Name: name, Icon: icon}
	now := timestamp(time.Now())
	err = s.db.QueryRowContext(ctx, `INSERT INTO clipboard_groups(id,name,icon,sort_order,created_at,updated_at)
		SELECT ?,?,?,COALESCE(MAX(sort_order),-1)+1,?,? FROM clipboard_groups RETURNING sort_order`, g.ID, name, icon, now, now).Scan(&g.Order)
	if err != nil {
		return Group{}, err
	}
	return g, nil
}
func (s *Store) Groups(ctx context.Context) ([]Group, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,icon,is_hidden,sort_order FROM clipboard_groups ORDER BY sort_order,created_at,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Group{}
	for rows.Next() {
		var g Group
		if err := rows.Scan(&g.ID, &g.Name, &g.Icon, &g.Hidden, &g.Order); err != nil {
			return nil, err
		}
		list = append(list, g)
	}
	return list, rows.Err()
}
func (s *Store) UpdateGroup(ctx context.Context, g Group) error {
	return s.updateOne(ctx, "UPDATE clipboard_groups SET name=?,icon=?,is_hidden=?,sort_order=?,updated_at=? WHERE id=?",
		g.Name, g.Icon, g.Hidden, g.Order, timestamp(time.Now()), g.ID)
}
func (s *Store) DeleteGroup(ctx context.Context, id string) error {
	return s.updateOne(ctx, "DELETE FROM clipboard_groups WHERE id=?", id)
}

// SetGroupLayout 在同一事务内提交排列及可见性；任一 id 已删除时整次编辑回滚。
func (s *Store) SetGroupLayout(ctx context.Context, ordered, visible []string) error {
	visibility := make(map[string]bool, len(visible))
	for _, id := range visible {
		visibility[id] = true
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := timestamp(time.Now())
	seen := make(map[string]bool, len(ordered))
	for i, id := range ordered {
		if seen[id] {
			return fmt.Errorf("duplicate group %q", id)
		}
		seen[id] = true
		res, err := tx.ExecContext(ctx, "UPDATE clipboard_groups SET sort_order=?,is_hidden=?,updated_at=? WHERE id=?", i, !visibility[id], now, id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return sql.ErrNoRows
		}
	}
	return tx.Commit()
}
