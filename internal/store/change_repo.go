package store

import (
	"database/sql"

	"subnet-lifecycle/internal/domain"
)

const changeColumns = `id, network_id, action, before_status, after_status,
	owner_before, owner_after, detail, request_id, created_at`

func scanChange(row interface{ Scan(...any) error }) (domain.ChangeLog, error) {
	var c domain.ChangeLog
	var ownerBefore, ownerAfter sql.NullString
	var detail sql.NullString
	if err := row.Scan(
		&c.ID, &c.NetworkID, &c.Action, &c.BeforeStatus, &c.AfterStatus,
		&ownerBefore, &ownerAfter, &detail, &c.RequestID, &c.CreatedAt,
	); err != nil {
		return c, err
	}
	c.OwnerBefore = nsPtr(ownerBefore)
	c.OwnerAfter = nsPtr(ownerAfter)
	c.Detail = detail.String
	return c, nil
}

// InsertChange appends one change_log row inside the given transaction.
func (s *Store) InsertChange(tx *sql.Tx, c domain.ChangeLog) error {
	return s.InsertChanges(tx, []domain.ChangeLog{c})
}

// InsertChanges appends change_log rows inside the given transaction.
func (s *Store) InsertChanges(tx *sql.Tx, changes []domain.ChangeLog) error {
	if len(changes) == 0 {
		return nil
	}

	stmt, err := tx.Prepare(`
INSERT INTO change_log (network_id, action, before_status, after_status,
	owner_before, owner_after, detail, request_id, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, c := range changes {
		detail := c.Detail
		if c.DetailPayload != nil {
			detail = string(c.DetailPayload)
		}
		if _, err := stmt.Exec(
			c.NetworkID,
			c.Action,
			string(c.BeforeStatus),
			string(c.AfterStatus),
			c.OwnerBefore,
			c.OwnerAfter,
			detail,
			c.RequestID,
			c.CreatedAt,
		); err != nil {
			return err
		}
	}
	return nil
}

// ListChangesByNetwork returns change rows for one network, newest first,
// optionally limited by the given filter (ignoring its NetworkID field,
// which is fixed by the caller).
func (s *Store) ListChangesByNetwork(networkID int64, f domain.ChangeFilter, page, pageSize int) ([]domain.ChangeLog, int, error) {
	f.NetworkID = &networkID
	return s.listChanges(f, page, pageSize)
}

// ListChanges returns change rows matching the filter across all networks.
func (s *Store) ListChanges(f domain.ChangeFilter, page, pageSize int) ([]domain.ChangeLog, int, error) {
	return s.listChanges(f, page, pageSize)
}

func (s *Store) listChanges(f domain.ChangeFilter, page, pageSize int) ([]domain.ChangeLog, int, error) {
	where, args := changeWhere(f)

	countRow := s.db.QueryRow(`SELECT COUNT(*) FROM change_log`+where, args...)
	var total int
	if err := countRow.Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.Query(
		`SELECT `+changeColumns+` FROM change_log`+where+
			` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, pageSize, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []domain.ChangeLog
	for rows.Next() {
		c, err := scanChange(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

func changeWhere(f domain.ChangeFilter) (string, []any) {
	var conds []string
	var args []any
	if f.NetworkID != nil {
		conds = append(conds, "network_id = ?")
		args = append(args, *f.NetworkID)
	}
	if f.Action != "" {
		conds = append(conds, "action = ?")
		args = append(args, f.Action)
	}
	if f.RequestID != "" {
		conds = append(conds, "request_id = ?")
		args = append(args, f.RequestID)
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + joinCond(conds), args
}

func joinCond(conds []string) string {
	out := conds[0]
	for _, c := range conds[1:] {
		out += " AND " + c
	}
	return out
}
