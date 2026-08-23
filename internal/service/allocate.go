package service

import (
	"database/sql"
	"time"

	"subnet-lifecycle/internal/domain"
)

func validateAllocateRequest(req AllocateRequest, n domain.Network, now time.Time) error {
	if n.Status != domain.StatusAvailable && n.Status != domain.StatusReserved {
		return domain.NewError(domain.CodeInvalidState,
			"only available or reserved networks can be allocated")
	}
	if req.RequestedCapacity < 0 {
		return domain.NewError(domain.CodeInvalidPrefix,
			"requested_capacity must be non-negative")
	}
	if req.RequestedCapacity > 0 && req.RequestedCapacity > n.Capacity {
		return domain.NewError(domain.CodeCapacityExceeded,
			"requested_capacity exceeds network capacity")
	}
	if req.ExpiresAt == nil {
		return nil
	}
	if !req.ReserveOnly {
		return domain.NewError(domain.CodeInvalidPrefix,
			"expires_at requires reserve_only")
	}
	if !req.ExpiresAt.After(now) {
		return domain.NewError(domain.CodeInvalidPrefix,
			"expires_at must be in the future")
	}
	return nil
}

func (s *Service) persistAllocation(tx *sql.Tx, n domain.Network, req AllocateRequest,
	target domain.Status, owner *string, result domain.Network, requestID string,
	updatedAt time.Time) error {
	if err := s.store.UpdateNetworkStatus(tx, n.ID, target, req.Purpose, owner, updatedAt); err != nil {
		return err
	}
	if req.ReserveOnly {
		if err := s.store.UpdateNetworkExpiry(tx, n.ID, req.ExpiresAt, updatedAt); err != nil {
			return err
		}
	}
	cl := changeLog(n.ID, "allocate", n.Status, target, n.Owner, owner,
		map[string]any{
			"purpose":       req.Purpose,
			"reserve_only":  req.ReserveOnly,
			"expires_at":    req.ExpiresAt,
			"before_status": n.Status,
			"snapshot":      result.Snapshot(),
		}, requestID)
	return s.store.InsertChange(tx, cl)
}

// Allocate marks an available (or reserved) network as allocated, or reserves
// it when ReserveOnly is set. Owner is required and must be non-empty. When
// ReserveOnly is set with an ExpiresAt, the reservation carries an expiry the
// background reaper will later enforce. DryRun runs the full validation and
// computes the resulting state without persisting anything.
func (s *Service) Allocate(id int64, req AllocateRequest, requestID string) (domain.Network, error) {
	if req.Owner == "" {
		return domain.Network{}, domain.NewError(domain.CodeInvalidPrefix, "owner is required")
	}
	n, err := s.store.GetNetworkByID(id)
	if err != nil {
		return domain.Network{}, domain.NewError(domain.CodeNetworkNotFound, "network not found")
	}
	if err := validateAllocateRequest(req, n, s.now()); err != nil {
		return domain.Network{}, err
	}

	target := domain.StatusAllocated
	if req.ReserveOnly {
		target = domain.StatusReserved
	}

	owner := req.Owner
	updatedAt := s.now()

	// Compute the resulting in-memory state for both dry-run and real paths.
	result := n
	result.Status = target
	result.Owner = &owner
	result.Purpose = req.Purpose
	result.ExpiresAt = req.ExpiresAt
	result.UpdatedAt = updatedAt

	if req.DryRun {
		return result, nil
	}

	err = s.tx(func(tx *sql.Tx) error {
		return s.persistAllocation(tx, n, req, target, &owner, result, requestID, updatedAt)
	})
	if err != nil {
		return domain.Network{}, err
	}
	return result, nil
}
