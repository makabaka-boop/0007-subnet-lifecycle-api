package store

import (
	"database/sql"
	"encoding/json"
	"time"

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

// NormalizeDetail renders a change-log detail payload into a deterministic
// JSON document. Because many change-log details embed Network.Snapshot()
// maps, the payload can still alias *string and *time.Time pointers that are
// owned by the originating Network value. Materializing those scalars here
// decouples the persisted audit row from the in-memory network value that
// produced it, so the persisted detail is whatever the payload contained at
// serialization time rather than a live view of later field mutations.
func NormalizeDetail(payload any) (string, error) {
	if payload == nil {
		return "null", nil
	}
	normalized := normalizeDetailNode(payload)
	b, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// normalizeDetailNode walks a detail payload and returns a deep, pointer-free
// copy: maps and slices are re-allocated so the result owns its storage,
// *string is dereferenced to a plain string (or nil), and *time.Time is
// rendered into its canonical RFC3339 representation.
func normalizeDetailNode(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalizeDetailNode(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = normalizeDetailNode(val)
		}
		return out
	case *string:
		if t == nil {
			return nil
		}
		return *t
	case *time.Time:
		if t == nil {
			return nil
		}
		return t.UTC().Format(time.RFC3339)
	default:
		return v
	}
}

// InsertChange appends one change_log row inside the given transaction.
func (s *Store) InsertChange(tx *sql.Tx, c domain.ChangeLog) error {
	_, err := tx.Exec(`
INSERT INTO change_log (network_id, action, before_status, after_status,
	owner_before, owner_after, detail, request_id, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.NetworkID, c.Action, string(c.BeforeStatus), string(c.AfterStatus),
		c.OwnerBefore, c.OwnerAfter, c.Detail, c.RequestID, c.CreatedAt)
	return err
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
