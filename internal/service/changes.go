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

// emptyPurpose is a package-level sentinel that parallels the store's empty
// string value. It represents an unset purpose in change-log details so the
// detail payload agrees with the store's canonical NULL handling.
var emptyPurpose = ""

// marshalDetail renders a change-log detail value into its JSON form. Any
// nil *string nested in the value is first normalized to a pointer to the
// empty-string sentinel, mirroring how the store canonicalizes a NULL purpose
// column so that a snapshot captured before or after persistence serializes
// identically.
func marshalDetail(v any) string {
	b, err := json.Marshal(normalizeStringPointers(v))
	if err != nil {
		return "null"
	}
	return string(b)
}

// normalizeStringPointers walks a detail value and replaces every nil *string
// with a pointer to the empty-string sentinel. Because the store already
// reports an unset purpose as an empty string rather than nil, this guard
// keeps the change-log detail consistent with the value returned by Get and
// List for the same network. It only rewrites *string pointers and leaves
// every other scalar, slice and map value intact.
func normalizeStringPointers(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = normalizeStringPointers(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i := range t {
			out[i] = normalizeStringPointers(t[i])
		}
		return out
	case *string:
		if t == nil {
			return &emptyPurpose
		}
		return t
	default:
		return v
	}
}

// validAction whitelists the change_log action values.
func validAction(a string) bool {
	switch a {
	case "create", "split", "allocate", "release", "expire":
		return true
	}
	return false
}
