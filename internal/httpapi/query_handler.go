package httpapi

import (
	"net/http"
	"strconv"

	"subnet-lifecycle/internal/domain"
	"subnet-lifecycle/internal/service"
)

// parsePagination reads page/page_size query parameters, returning a
// domain.Pagination with sensible zero values for the service to normalize.
func parsePagination(r *http.Request) (domain.Pagination, error) {
	var p domain.Pagination
	if v := r.URL.Query().Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return p, domain.NewError(domain.CodeInvalidQuery, "invalid page")
		}
		p.Page = n
	}
	if v := r.URL.Query().Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return p, domain.NewError(domain.CodeInvalidQuery, "invalid page_size")
		}
		p.PageSize = n
	}
	return p, nil
}

// parseOptionalStatus reads an optional status filter, validating it.
func parseOptionalStatus(r *http.Request) (domain.Status, error) {
	v := r.URL.Query().Get("status")
	if v == "" {
		return "", nil
	}
	status := domain.Status(v)
	if !domain.ValidStatus(status) {
		return "", domain.NewError(domain.CodeInvalidQuery, "invalid status filter")
	}
	return status, nil
}

// parseOptionalInt64 reads an optional int64 query parameter by name.
func parseOptionalInt64(r *http.Request, name string) (*int64, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return nil, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil, domain.NewError(domain.CodeInvalidQuery, "invalid "+name)
	}
	return &n, nil
}

// list handles GET /api/v1/networks with filters and pagination.
func (h *networkHandler) list(w http.ResponseWriter, r *http.Request) {
	status, err := parseOptionalStatus(r)
	if err != nil {
		writeError(w, err)
		return
	}
	parentID, err := parseOptionalInt64(r, "parent_id")
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := parsePagination(r)
	if err != nil {
		writeError(w, err)
		return
	}

	req := service.ListRequest{
		NetworkFilter: domain.NetworkFilter{
			CIDR:     r.URL.Query().Get("cidr"),
			Status:   status,
			ParentID: parentID,
			Owner:    r.URL.Query().Get("owner"),
		},
		Pagination: page,
	}
	res, err := h.svc.List(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// summary handles GET /api/v1/networks/summary.
func (h *networkHandler) summary(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.Summary()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// changes handles GET /api/v1/networks/{id}/changes.
func (h *networkHandler) changes(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := parsePagination(r)
	if err != nil {
		writeError(w, err)
		return
	}
	req := service.ChangesRequest{
		ChangeFilter: domain.ChangeFilter{
			Action:    r.URL.Query().Get("action"),
			RequestID: r.URL.Query().Get("request_id"),
		},
		Pagination: page,
	}
	res, err := h.svc.ForNetwork(id, req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// allChanges handles GET /api/v1/changes with optional filters.
func (h *networkHandler) allChanges(w http.ResponseWriter, r *http.Request) {
	networkID, err := parseOptionalInt64(r, "network_id")
	if err != nil {
		writeError(w, err)
		return
	}
	page, err := parsePagination(r)
	if err != nil {
		writeError(w, err)
		return
	}
	req := service.ChangesRequest{
		ChangeFilter: domain.ChangeFilter{
			NetworkID: networkID,
			Action:    r.URL.Query().Get("action"),
			RequestID: r.URL.Query().Get("request_id"),
		},
		Pagination: page,
	}
	res, err := h.svc.All(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
