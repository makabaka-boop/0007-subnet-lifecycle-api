package service

import (
	"subnet-lifecycle/internal/domain"
)

// ListRequest describes the query parameters of the network list endpoint.
type ListRequest struct {
	domain.NetworkFilter
	domain.Pagination
}

// ListResult is the service-level result of a paged network listing.
type ListResult = domain.PageResult[domain.Network]

// defaultPageSize and maxPageSize bound pagination so a single request can
// never force an unbounded result set.
const (
	defaultPageSize = 20
	maxPageSize     = 100
)

// normalizePage coerces page/pageSize into safe bounds.
func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = defaultPageSize
	}
	if pageSize > maxPageSize {
		pageSize = maxPageSize
	}
	return page, pageSize
}

// List returns a filtered, paginated view of all networks.
func (s *Service) List(req ListRequest) (ListResult, error) {
	if req.Status != "" && !domain.ValidStatus(req.Status) {
		return ListResult{}, domain.NewError(domain.CodeInvalidQuery, "invalid status filter")
	}
	page, pageSize := normalizePage(req.Page, req.PageSize)
	items, total, err := s.store.ListNetworks(req.NetworkFilter, page, pageSize)
	if err != nil {
		return ListResult{}, err
	}
	return ListResult{
		Items: items,
		Meta: domain.PageMeta{
			Page:     page,
			PageSize: pageSize,
			Total:    total,
		},
	}, nil
}
