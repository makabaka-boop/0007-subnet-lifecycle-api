package service

import (
	"database/sql"

	"subnet-lifecycle/internal/domain"
)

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
		return result, nil
	}

	err = s.tx(func(tx *sql.Tx) error {
		if err := s.store.UpdateNetworkStatus(tx, n.ID, target, purpose, &owner, s.now()); err != nil {
			return err
		}
		if req.ExpiresAt != nil {
			if err := s.store.UpdateNetworkExpiry(tx, n.ID, req.ExpiresAt, s.now()); err != nil {
				return err
			}
		}

		// The audit detail must reflect the purpose supplied by the caller, so
		// capture the value into a fresh local that is independent of the
		// request pointer and the in-memory result. The change log is
		// serialized and persisted below, before this call returns, with the
		// original purpose intact.
		var auditPurpose *string
		if purpose != nil {
			v := *purpose
			auditPurpose = &v
		}
		cl := changeLog(n.ID, "allocate", oldStatus, target, oldOwner, &owner,
			map[string]any{
				"purpose":       auditPurpose,
				"reserve_only":  req.ReserveOnly,
				"expires_at":    req.ExpiresAt,
				"before_status": oldStatus,
				"snapshot":      result.Snapshot(),
			}, requestID)
		return s.store.InsertChange(tx, cl)
	})
	if err != nil {
		return domain.Network{}, err
	}
	return result, nil
}
