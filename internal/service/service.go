package service

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"time"

	"subnet-lifecycle/internal/domain"
	"subnet-lifecycle/internal/store"
)

// Service orchestrates business rules and transaction boundaries.
type Service struct {
	store     *store.Store
	minPrefix int
	maxPrefix int
	clock     func() time.Time
}

// New builds a Service with the given dependencies.
func New(st *store.Store, minPrefix, maxPrefix int) *Service {
	return &Service{
		store:     st,
		minPrefix: minPrefix,
		maxPrefix: maxPrefix,
		clock:     func() time.Time { return time.Now().UTC() },
	}
}

// SetClock installs a custom clock (used by tests and the reaper).
func (s *Service) SetClock(fn func() time.Time) {
	if fn != nil {
		s.clock = fn
	}
}

// Store exposes the underlying store for the background reaper in main.
func (s *Service) Store() *store.Store { return s.store }

// CreateRequest is the payload for registering a network.
type CreateRequest struct {
	CIDR        string  `json:"cidr"`
	ParentID    *int64  `json:"parent_id,omitempty"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	DryRun      bool    `json:"dry_run,omitempty"`
}

// SplitRequest is the payload for splitting a network.
type SplitRequest struct {
	NewPrefix int `json:"new_prefix"`
}

// AllocateRequest is the payload for allocating/reserving a network.
type AllocateRequest struct {
	Owner             string     `json:"owner"`
	Purpose           *string    `json:"purpose,omitempty"`
	ReserveOnly       bool       `json:"reserve_only,omitempty"`
	ExpiresAt         *time.Time `json:"expires_at,omitempty"`
	RequestedCapacity int64      `json:"requested_capacity,omitempty"`
	DryRun            bool       `json:"dry_run,omitempty"`
}

// SplitResult returns a parent and its generated children.
type SplitResult struct {
	Parent   domain.Network   `json:"parent"`
	Children []domain.Network `json:"children"`
}

func (s *Service) now() time.Time { return s.clock() }

type changeDetailEncoder struct {
	buf bytes.Buffer
}

func (e *changeDetailEncoder) encode(detail any) []byte {
	e.buf.Reset()
	if err := json.NewEncoder(&e.buf).Encode(detail); err != nil {
		return nil
	}
	// Detach from the reused buffer: without copying, every DetailPayload
	// returned from this encoder would alias the same backing array, so a
	// later Reset/Encode in the loop would silently overwrite prior rows
	// (and leave tails from longer encodings), corrupting change_log.detail
	// for batched operations such as Split.
	return bytes.Clone(e.buf.Bytes())
}

func (e *changeDetailEncoder) changeLog(netID int64, action string, before, after domain.Status, ownerBefore, ownerAfter *string, detail any, requestID string) domain.ChangeLog {
	return domain.ChangeLog{
		NetworkID:     netID,
		Action:        action,
		BeforeStatus:  before,
		AfterStatus:   after,
		OwnerBefore:   ownerBefore,
		OwnerAfter:    ownerAfter,
		DetailPayload: e.encode(detail),
		RequestID:     requestID,
		CreatedAt:     time.Now().UTC(),
	}
}

func changeLog(netID int64, action string, before, after domain.Status, ownerBefore, ownerAfter *string, detail any, requestID string) domain.ChangeLog {
	var encoder changeDetailEncoder
	return encoder.changeLog(netID, action, before, after, ownerBefore, ownerAfter, detail, requestID)
}

// tx runs fn inside a transaction with commit/rollback handling.
func (s *Service) tx(fn func(*sql.Tx) error) error {
	tx, err := s.store.DB().Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}
