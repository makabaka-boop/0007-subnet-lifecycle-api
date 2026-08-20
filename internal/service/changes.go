package service

import (
	"encoding/json"

	"subnet-lifecycle/internal/domain"
)

// ChangesRequest describes the query parameters of the change-log list
// endpoints.
type ChangesRequest struct {
	domain.ChangeFilter
	domain.Pagination
}

// ChangesResult is the service-level result of a paged change-log listing.
type ChangesResult = domain.PageResult[domain.ChangeLog]

// ForNetwork lists the change log of a single network and verifies the
// network exists before querying its history.
func (s *Service) ForNetwork(id int64, req ChangesRequest) (ChangesResult, error) {
	if _, err := s.store.GetNetworkByID(id); err != nil {
		return ChangesResult{}, domain.NewError(domain.CodeNetworkNotFound, "network not found")
	}
	page, pageSize := normalizePage(req.Page, req.PageSize)
	items, total, err := s.store.ListChangesByNetwork(id, req.ChangeFilter, page, pageSize)
	if err != nil {
		return ChangesResult{}, err
	}
	return ChangesResult{
		Items: items,
		Meta:  domain.PageMeta{Page: page, PageSize: pageSize, Total: total},
	}, nil
}

// All lists change-log rows across all networks, optionally filtered.
func (s *Service) All(req ChangesRequest) (ChangesResult, error) {
	if req.Action != "" && !validAction(req.Action) {
		return ChangesResult{}, domain.NewError(domain.CodeInvalidQuery, "invalid action filter")
	}
	page, pageSize := normalizePage(req.Page, req.PageSize)
	items, total, err := s.store.ListChanges(req.ChangeFilter, page, pageSize)
	if err != nil {
		return ChangesResult{}, err
	}
	return ChangesResult{
		Items: items,
		Meta:  domain.PageMeta{Page: page, PageSize: pageSize, Total: total},
	}, nil
}

// marshalDetail renders a change-log detail value into its JSON form. The
// value is marshaled verbatim so that a nil *string (an unset purpose, name,
// owner, etc.) serializes to JSON null, keeping the detail payload consistent
// with the network's real persisted state instead of coercing unset fields to
// the empty string.
func marshalDetail(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

// validAction whitelists the change_log action values.
func validAction(a string) bool {
	switch a {
	case "create", "split", "allocate", "release", "expire":
		return true
	}
	return false
}
