package service

import "subnet-lifecycle/internal/domain"

// Get returns a single network by id, mapping a missing row to a domain
// network_not_found error.
func (s *Service) Get(id int64) (domain.Network, error) {
	n, err := s.store.GetNetworkByID(id)
	if err != nil {
		return domain.Network{}, domain.NewError(domain.CodeNetworkNotFound, "network not found")
	}
	return n, nil
}
