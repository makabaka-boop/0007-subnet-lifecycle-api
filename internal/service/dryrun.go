package service

import (
	"context"

	"subnet-lifecycle/internal/domain"
)

// DryRunCreate runs the full create validation (CIDR canonicalization, prefix
// bounds, parent containment and sibling overlap) and returns the network
// that would be persisted, without touching the database. It is a thin,
// safe wrapper over Create using the DryRun flag so the two paths can never
// drift apart.
func (s *Service) DryRunCreate(req CreateRequest) (domain.Network, error) {
	req.DryRun = true
	return s.Create(req, "")
}

// DryRunAllocate runs the full allocate validation and returns the network
// that would result, without persisting anything or appending a change log.
func (s *Service) DryRunAllocate(ctx context.Context, id int64, req AllocateRequest) (result domain.Network, err error) {
	preview, err := s.store.BeginAllocationPreview(ctx, id)
	if err != nil {
		return domain.Network{}, domain.NewError(domain.CodeNetworkNotFound, "network not found")
	}
	defer func() {
		err = preview.Finish(err)
	}()

	result, err = s.allocationResult(preview.Network, req)
	return result, err
}
