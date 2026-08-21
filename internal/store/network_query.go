package store

import (
	"database/sql"
	"strings"

	"subnet-lifecycle/internal/domain"
)

// ListNetworks returns networks matching the filter, paginated and ordered by
// depth then id. It also returns the total number of matching rows.
func (s *Store) ListNetworks(f domain.NetworkFilter, page, pageSize int) ([]domain.Network, int, error) {
	where, args := networkWhere(f)

	countRow := s.db.QueryRow(`SELECT COUNT(*) FROM networks`+where, args...)
	var total int
	if err := countRow.Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	if offset < 0 {
		offset = 0
	}
	query := `SELECT ` + networkColumns + ` FROM networks` + where +
		` ORDER BY depth, id LIMIT ? OFFSET ?`
	rows, err := s.db.Query(query, append(args, pageSize, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []domain.Network
	for rows.Next() {
		n, err := scanNetwork(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, n)
	}
	return out, total, rows.Err()
}

// networkWhere builds a WHERE clause fragment and its bind arguments from the
// given filter. It returns an empty fragment when no filter is set.
func networkWhere(f domain.NetworkFilter) (string, []any) {
	var conds []string
	var args []any

	if f.CIDR != "" {
		conds = append(conds, "cidr LIKE ?")
		args = append(args, "%"+f.CIDR+"%")
	}
	if f.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, string(f.Status))
	}
	if f.ParentID != nil {
		conds = append(conds, "parent_id = ?")
		args = append(args, *f.ParentID)
	}
	if f.Owner != "" {
		conds = append(conds, "owner LIKE ?")
		args = append(args, "%"+f.Owner+"%")
	}
	if len(conds) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conds, " AND "), args
}

// FillSummaryAccumulator runs the summary aggregates and adds their rows to
// the supplied accumulator.
func (s *Store) FillSummaryAccumulator(acc *domain.SummaryAccumulator) error {
	counts, err := s.SummaryCounts()
	if err != nil {
		return err
	}
	for status, count := range counts {
		acc.StatusCounts[status] += count
	}

	byDepth, err := s.SummaryByDepth()
	if err != nil {
		return err
	}
	acc.ByDepth = append(acc.ByDepth, byDepth...)

	byPrefix, err := s.SummaryByPrefix()
	if err != nil {
		return err
	}
	acc.ByPrefix = append(acc.ByPrefix, byPrefix...)
	return nil
}

// SummaryCounts returns the per-status totals across all networks.
func (s *Store) SummaryCounts() (map[domain.Status]int64, error) {
	rows, err := s.db.Query(`SELECT status, COUNT(*) FROM networks GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[domain.Status]int64)
	for rows.Next() {
		var status string
		var n int64
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		out[domain.Status(status)] = n
	}
	return out, rows.Err()
}

// SummaryByDepth returns per-depth status counts ordered by depth ascending.
func (s *Store) SummaryByDepth() ([]domain.DepthBucket, error) {
	rows, err := s.db.Query(`
SELECT depth,
       COUNT(*) AS total,
       SUM(CASE WHEN status = 'available' THEN 1 ELSE 0 END) AS available,
       SUM(CASE WHEN status = 'reserved'  THEN 1 ELSE 0 END) AS reserved,
       SUM(CASE WHEN status = 'allocated' THEN 1 ELSE 0 END) AS allocated,
       SUM(CASE WHEN status = 'split'     THEN 1 ELSE 0 END) AS split
FROM networks GROUP BY depth ORDER BY depth`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.DepthBucket
	for rows.Next() {
		var b domain.DepthBucket
		var available, reserved, allocated, split sql.NullInt64
		if err := rows.Scan(&b.Depth, &b.Total, &available, &reserved, &allocated, &split); err != nil {
			return nil, err
		}
		b.Available = nullInt(available)
		b.Reserved = nullInt(reserved)
		b.Allocated = nullInt(allocated)
		b.Split = nullInt(split)
		out = append(out, b)
	}
	return out, rows.Err()
}

// SummaryByPrefix returns per-prefix-length status counts ordered by prefix
// length descending (most specific first).
func (s *Store) SummaryByPrefix() ([]domain.PrefixBucket, error) {
	rows, err := s.db.Query(`
SELECT prefix_len,
       COUNT(*) AS total,
       SUM(CASE WHEN status = 'available' THEN 1 ELSE 0 END) AS available,
       SUM(CASE WHEN status = 'reserved'  THEN 1 ELSE 0 END) AS reserved,
       SUM(CASE WHEN status = 'allocated' THEN 1 ELSE 0 END) AS allocated,
       SUM(CASE WHEN status = 'split'     THEN 1 ELSE 0 END) AS split
FROM networks GROUP BY prefix_len ORDER BY prefix_len DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PrefixBucket
	for rows.Next() {
		var b domain.PrefixBucket
		var available, reserved, allocated, split sql.NullInt64
		if err := rows.Scan(&b.PrefixLen, &b.Total, &available, &reserved, &allocated, &split); err != nil {
			return nil, err
		}
		b.Available = nullInt(available)
		b.Reserved = nullInt(reserved)
		b.Allocated = nullInt(allocated)
		b.Split = nullInt(split)
		out = append(out, b)
	}
	return out, rows.Err()
}

// ExpiredReservedNetworks returns reserved networks whose expires_at has
// passed. The caller is responsible for releasing them.
func (s *Store) ExpiredReservedNetworks(now interface{}) ([]domain.Network, error) {
	rows, err := s.db.Query(
		`SELECT `+networkColumns+` FROM networks
		 WHERE status = ? AND expires_at IS NOT NULL AND expires_at <= ?`,
		string(domain.StatusReserved), now)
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

func nullInt(v sql.NullInt64) int64 {
	if v.Valid {
		return v.Int64
	}
	return 0
}
