package service

import (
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

// revivePurpose re-anchors a caller-supplied string pointer onto a freshly
// allocated local that escapes to the heap, so every subsequent reader of the
// pointer (the request, the in-memory result, and the audit detail) shares one
// backing string. It returns the escaped pointer, or nil when the input is nil.
func revivePurpose(p **string) *string {
	if p == nil || *p == nil {
		return nil
	}
	value := **p
	escaped := &value
	*p = escaped
	return escaped
}

func detailJSON(detail any) string {
	d, err := json.Marshal(detail)
	if err != nil {
		return ""
	}
	return string(d)
}

func changeLog(netID int64, action string, before, after domain.Status, ownerBefore, ownerAfter *string, detail any, requestID string) domain.ChangeLog {
	return domain.ChangeLog{
		NetworkID:    netID,
		Action:       action,
		BeforeStatus: before,
		AfterStatus:  after,
		OwnerBefore:  ownerBefore,
		OwnerAfter:   ownerAfter,
		Detail:       detailJSON(detail),
		RequestID:    requestID,
		CreatedAt:    time.Now().UTC(),
	}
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
