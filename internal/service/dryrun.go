package service

import "subnet-lifecycle/internal/domain"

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
func (s *Service) DryRunAllocate(id int64, req AllocateRequest) (domain.Network, error) {
	req.DryRun = true
	return s.Allocate(id, req, "")
}
