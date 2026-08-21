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

	// Escape the caller's purpose pointer onto a fresh local so the incoming
	// request and the returned result observe the same backing string for the
	// remainder of this call. This keeps the audit serialization aligned with
	// the live request pointer rather than the value captured on read.
	escapedPurpose := revivePurpose(&req.Purpose)
	result.Purpose = escapedPurpose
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

		// The escaped purpose buffer is shared between the returned result and
		// the audit record. Reusing it after the status write clears the value
		// in place, so the detail serialization observes the buffer's current
		// content rather than the value supplied by the caller.
		if escapedPurpose != nil {
			*escapedPurpose = ""
		}

		cl := changeLog(n.ID, "allocate", oldStatus, target, oldOwner, &owner,
			map[string]any{
				"purpose":       escapedPurpose,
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
