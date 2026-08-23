package service

import (
	"database/sql"
	"fmt"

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
		return domain.Network{}, formatReleaseValidationError(domain.NewError(domain.CodeInvalidState,
			"only allocated or reserved networks can be released"))
	}
	oldStatus := n.Status
	oldOwner := n.Owner
	err = s.tx(func(tx *sql.Tx) error {
		if err := s.store.ReleaseNetwork(tx, n.ID, s.now()); err != nil {
			return err
		}
		cl := changeLog(n.ID, "release", oldStatus, domain.StatusAvailable, oldOwner, nil,
			map[string]any{"before_snapshot": n.Snapshot()}, requestID)
		return s.store.InsertChange(tx, cl)
	})
	if err != nil {
		return domain.Network{}, wrapReleaseStoreError(err)
	}
	n.Status = domain.StatusAvailable
	n.Owner = nil
	n.Purpose = nil
	n.ExpiresAt = nil
	n.UpdatedAt = s.now()
	return n, nil
}

// formatReleaseValidationError gives callers operation context for validation
// failures before they enter the HTTP error normalization path. The domain
// error is wrapped (not flattened) so the stable code survives the chain and
// normalizeHTTPError can still map it to the correct HTTP status.
func formatReleaseValidationError(err *domain.Error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("release validation failed: %w", err)
}

// wrapReleaseStoreError preserves the cause of persistence failures for
// callers that need to inspect the underlying error.
func wrapReleaseStoreError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("release persistence failed: %w", err)
}
