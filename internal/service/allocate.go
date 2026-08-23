package service

import (
	"context"
	"database/sql"

	"subnet-lifecycle/internal/domain"
)

// Allocate marks an available (or reserved) network as allocated, or reserves
// it when ReserveOnly is set. Owner is required and must be non-empty. When
// ReserveOnly is set with an ExpiresAt, the reservation carries an expiry the
// background reaper will later enforce. DryRun runs the full validation and
// computes the resulting state without persisting anything.
func (s *Service) Allocate(id int64, req AllocateRequest, requestID string, contexts ...context.Context) (domain.Network, error) {
	requestCtx := contextOrBackground(contexts...)
	if req.Owner == "" {
		return domain.Network{}, domain.NewError(domain.CodeInvalidPrefix, "owner is required")
	}
	n, err := s.store.GetNetworkByID(id)
	if err != nil {
		return domain.Network{}, domain.NewError(domain.CodeNetworkNotFound, "network not found")
	}
	if n.Status != domain.StatusAvailable && n.Status != domain.StatusReserved {
		return domain.Network{}, domain.NewError(domain.CodeInvalidState,
			"only available or reserved networks can be allocated")
	}

	// A declared capacity request must fit within the network's usable hosts.
	if req.RequestedCapacity < 0 {
		return domain.Network{}, domain.NewError(domain.CodeInvalidPrefix,
			"requested_capacity must be non-negative")
	}
	if req.RequestedCapacity > 0 && req.RequestedCapacity > n.Capacity {
		return domain.Network{}, domain.NewError(domain.CodeCapacityExceeded,
			"requested_capacity exceeds network capacity")
	}

	target := domain.StatusAllocated
	if req.ReserveOnly {
		target = domain.StatusReserved
	}

	// Expiry is only meaningful for reservations and must be in the future.
	if req.ExpiresAt != nil {
		if !req.ReserveOnly {
			return domain.Network{}, domain.NewError(domain.CodeInvalidPrefix,
				"expires_at requires reserve_only")
		}
		if !req.ExpiresAt.After(s.now()) {
			return domain.Network{}, domain.NewError(domain.CodeInvalidPrefix,
				"expires_at must be in the future")
		}
	}

	owner := req.Owner
	oldOwner := n.Owner
	oldStatus := n.Status
	purpose := req.Purpose

	// Compute the resulting in-memory state for both dry-run and real paths.
	result := n
	result.Status = target
	result.Owner = &owner
	result.Purpose = purpose
	result.ExpiresAt = req.ExpiresAt
	result.UpdatedAt = s.now()

	if req.DryRun {
		if err := requestCtx.Err(); err != nil {
			return domain.Network{}, mapContextError(err)
		}
		return result, nil
	}

	// Honour client cancellation before persisting: a request that was
	// cancelled after delivery must not report success nor leave an
	// allocation or audit row behind. The request context (not a fresh
	// background context) is threaded through the transaction and store
	// calls so the existing preflight checks abort before any write.
	if err := requestCtx.Err(); err != nil {
		return domain.Network{}, mapContextError(err)
	}

	// Persist the validated state and its audit record atomically.
	err = s.tx(func(tx *sql.Tx) error {
		if err := s.store.UpdateNetworkStatus(tx, n.ID, target, purpose, &owner, s.now(), requestCtx); err != nil {
			return err
		}
		if req.ExpiresAt != nil {
			if err := s.store.UpdateNetworkExpiry(tx, n.ID, req.ExpiresAt, s.now(), requestCtx); err != nil {
				return err
			}
		}
		cl := changeLog(n.ID, "allocate", oldStatus, target, oldOwner, &owner,
			map[string]any{
				"purpose":       purpose,
				"reserve_only":  req.ReserveOnly,
				"expires_at":    req.ExpiresAt,
				"before_status": oldStatus,
				"snapshot":      result.Snapshot(),
			}, requestID)
		return s.store.InsertChange(tx, cl, requestCtx)
	}, requestCtx)
	if err != nil {
		return domain.Network{}, mapContextError(err)
	}
	return result, nil
}

// mapContextError translates a context cancellation or deadline error into a
// stable domain error so the HTTP layer can map it to a client-facing status
// instead of a generic internal failure. Non-context errors are returned
// unchanged so callers do not need to branch on the cause themselves.
func mapContextError(err error) error {
	if err == nil {
		return nil
	}
	switch err {
	case context.Canceled:
		return domain.NewError(domain.CodeRequestCancelled, "request was cancelled")
	case context.DeadlineExceeded:
		return domain.NewError(domain.CodeRequestCancelled, "request timed out")
	default:
		return err
	}
}
