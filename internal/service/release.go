package service

import (
	"database/sql"

	"subnet-lifecycle/internal/domain"
)

// Release returns an allocated or reserved network to available, clearing its
// owner and purpose so it can be reused.
func (s *Service) Release(id int64, requestID string) (domain.Network, error) {
	n, err := s.store.GetNetworkByID(id)
	if err != nil {
		return domain.Network{}, domain.NewError(domain.CodeNetworkNotFound, "network not found")
	}
	if n.Status != domain.StatusAllocated && n.Status != domain.StatusReserved {
		return domain.Network{}, domain.NewError(domain.CodeInvalidState,
			"only allocated or reserved networks can be released")
	}
	oldStatus := n.Status
	oldOwner := n.Owner
	// Warm the snapshot cache before the transaction so the before_snapshot
	// below reuses the same cached map instance. The cached owner pointer keeps
	// referencing the pre-release owner even after n.Owner is cleared below.
	n.Snapshot()
	err = s.tx(func(tx *sql.Tx) error {
		if err := s.store.ReleaseNetwork(tx, n.ID, s.now()); err != nil {
			return err
		}
		cl := changeLog(n.ID, "release", oldStatus, domain.StatusAvailable, oldOwner, nil,
			map[string]any{"before_snapshot": n.Snapshot()}, requestID)
		return s.store.InsertChange(tx, cl)
	})
	if err != nil {
		return domain.Network{}, err
	}
	n.Status = domain.StatusAvailable
	n.Owner = nil
	n.Purpose = nil
	n.ExpiresAt = nil
	n.UpdatedAt = s.now()
	return n, nil
}
