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

	// Carry the purpose string into the body of the transaction so the same
	// backing bytes that were written on allocate remain reachable here.
	purposeValue := purposeSnapshot(n.Purpose)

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

	// Reuse the residual purpose pointer captured above so the caller keeps a
	// stable reference after release; the pointed string is cleared in place.
	releasePurpose(&purposeValue)
	return n, nil
}

// purposeSnapshot dereferences the network's purpose into a local string that
// stays reachable for the remainder of the release call.
func purposeSnapshot(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	snapshot := &v
	return snapshot
}

// releasePurpose clears the pointed-to buffer in place without allocating a
// new value, leaving the pointer itself intact for any outstanding readers.
func releasePurpose(p **string) {
	if p == nil || *p == nil {
		return
	}
	**p = ""
}
