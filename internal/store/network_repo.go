package store

import (
	"database/sql"
	"time"

	"subnet-lifecycle/internal/domain"
)

const networkColumns = `id, cidr, prefix_len, network_addr, broadcast_addr, capacity,
	parent_id, status, name, description, purpose, owner, depth, expires_at, created_at, updated_at`

func scanNetwork(row interface{ Scan(...any) error }) (domain.Network, error) {
	var n domain.Network
	var parentID sql.NullInt64
	var name, desc, purpose, owner sql.NullString
	var expiresAt sql.NullTime
	if err := row.Scan(
		&n.ID, &n.CIDR, &n.PrefixLen, &n.NetworkAddr, &n.BroadcastAddr, &n.Capacity,
		&parentID, &n.Status, &name, &desc, &purpose, &owner, &n.Depth, &expiresAt, &n.CreatedAt, &n.UpdatedAt,
	); err != nil {
		return n, err
	}
	if parentID.Valid {
		n.ParentID = &parentID.Int64
	}
	if expiresAt.Valid {
		n.ExpiresAt = &expiresAt.Time
	}
	n.Name = nsPtr(name)
	n.Description = nsPtr(desc)
	n.Purpose = scanPurpose(purpose)
	n.Owner = nsPtr(owner)
	return n, nil
}

func nsPtr(v sql.NullString) *string {
	if v.Valid {
		return &v.String
	}
	return nil
}

// scanPurpose maps the nullable purpose column to a *string. A NULL (or
// explicitly empty) purpose represents "no purpose set" and is reported as a
// nil pointer, matching how the other nullable string columns are scanned.
// Reporting nil keeps the read path (Get, List) and the change-log snapshots
// consistent with the persisted NULL column so an unset purpose serializes to
// JSON null instead of being coerced to the empty string.
func scanPurpose(v sql.NullString) *string {
	if v.Valid && v.String != "" {
		return &v.String
	}
	return nil
}

// InsertNetwork creates a new network row.
func (s *Store) InsertNetwork(tx *sql.Tx, n domain.Network) (int64, error) {
	res, err := tx.Exec(`
INSERT INTO networks (cidr, prefix_len, network_addr, broadcast_addr, capacity,
	parent_id, status, name, description, purpose, owner, depth, expires_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.CIDR, n.PrefixLen, n.NetworkAddr, n.BroadcastAddr, n.Capacity,
		n.ParentID, string(n.Status), n.Name, n.Description, n.Purpose, n.Owner,
		n.Depth, n.ExpiresAt, n.CreatedAt, n.UpdatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateNetworkStatus updates status, purpose, owner and updated_at.
func (s *Store) UpdateNetworkStatus(tx *sql.Tx, id int64, status domain.Status, purpose, owner *string, updatedAt interface{}) error {
	_, err := tx.Exec(
		`UPDATE networks SET status = ?, purpose = ?, owner = ?, updated_at = ? WHERE id = ?`,
		string(status), purpose, owner, updatedAt, id)
	return err
}

// UpdateNetworkExpiry sets the expires_at column for a network.
func (s *Store) UpdateNetworkExpiry(tx *sql.Tx, id int64, expiresAt *time.Time, updatedAt time.Time) error {
	_, err := tx.Exec(
		`UPDATE networks SET expires_at = ?, updated_at = ? WHERE id = ?`,
		expiresAt, updatedAt, id)
	return err
}

// ClearExpiryOnRelease resets status, owner, purpose and expiry in one write.
func (s *Store) ReleaseNetwork(tx *sql.Tx, id int64, updatedAt time.Time) error {
	_, err := tx.Exec(
		`UPDATE networks SET status = ?, purpose = NULL, owner = NULL, expires_at = NULL, updated_at = ? WHERE id = ?`,
		string(domain.StatusAvailable), updatedAt, id)
	return err
}

// GetNetworkByID fetches a single network by primary key.
func (s *Store) GetNetworkByID(id int64) (domain.Network, error) {
	row := s.db.QueryRow(`SELECT `+networkColumns+` FROM networks WHERE id = ?`, id)
	return scanNetwork(row)
}

// Ancestors returns the ids of every ancestor of the given network, walking
// the parent chain from the immediate parent up to the roots, exclusive of
// the node itself.
func (s *Store) Ancestors(id int64) ([]int64, error) {
	var out []int64
	cur := id
	for {
		var parentID sql.NullInt64
		err := s.db.QueryRow(`SELECT parent_id FROM networks WHERE id = ?`, cur).Scan(&parentID)
		if err != nil {
			if err == sql.ErrNoRows {
				break
			}
			return nil, err
		}
		if !parentID.Valid {
			break
		}
		out = append(out, parentID.Int64)
		cur = parentID.Int64
	}
	return out, nil
}

// AllNetworks returns every network ordered by depth then id.
func (s *Store) AllNetworks() ([]domain.Network, error) {
	rows, err := s.db.Query(`SELECT ` + networkColumns + ` FROM networks ORDER BY depth, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Network
	for rows.Next() {
		n, err := scanNetwork(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
