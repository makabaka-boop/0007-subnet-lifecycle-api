package store

import (
	"database/sql"
	"time"
)

// RequestRecord stores a completed write response keyed by request id, used
// for idempotent replay.
type RequestRecord struct {
	RequestID    string
	Action       string
	StatusCode   int
	ResponseBody string
	CreatedAt    time.Time
}

// GetRequest fetches a previously recorded request by its id.
func (s *Store) GetRequest(requestID string) (RequestRecord, bool, error) {
	row := s.db.QueryRow(
		`SELECT request_id, action, status_code, response_body, created_at
		 FROM requests WHERE request_id = ?`, requestID)
	var rec RequestRecord
	if err := row.Scan(&rec.RequestID, &rec.Action, &rec.StatusCode, &rec.ResponseBody, &rec.CreatedAt); err != nil {
		if err == sql.ErrNoRows {
			return RequestRecord{}, false, nil
		}
		return RequestRecord{}, false, err
	}
	return rec, true, nil
}

// InsertRequest records a completed request, failing on duplicate request id.
func (s *Store) InsertRequest(tx *sql.Tx, rec RequestRecord) error {
	_, err := tx.Exec(
		`INSERT INTO requests (request_id, action, status_code, response_body, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		rec.RequestID, rec.Action, rec.StatusCode, rec.ResponseBody, rec.CreatedAt)
	return err
}
