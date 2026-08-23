package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"subnet-lifecycle/internal/domain"
	"subnet-lifecycle/internal/service"
)

type networkHandler struct {
	svc *service.Service
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return 0, domain.NewError(domain.CodeInvalidPrefix, "invalid network id")
	}
	return id, nil
}

func decodeBody(r *http.Request, dst any) error {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		return domain.NewError(domain.CodeInvalidJSON, "invalid JSON body: "+err.Error())
	}
	return nil
}

func decodeAllocateRequest(r *http.Request) (service.AllocateRequest, error) {
	var req service.AllocateRequest
	if err := decodeBody(r, &req); err != nil {
		return service.AllocateRequest{}, err
	}
	if req.ExpiresAt != nil {
		expiry := req.ExpiresAt.UTC()
		req.ExpiresAt = &expiry
	}
	return req, nil
}

// create handles POST /api/v1/networks.
func (h *networkHandler) createExec(r *http.Request) (int, any, error) {
	var req service.CreateRequest
	if err := decodeBody(r, &req); err != nil {
		return 0, nil, err
	}
	n, err := h.svc.Create(req, requestID(r))
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, n, nil
}

// split handles POST /api/v1/networks/{id}/split.
func (h *networkHandler) splitExec(r *http.Request) (int, any, error) {
	id, err := pathID(r)
	if err != nil {
		return 0, nil, err
	}
	var req service.SplitRequest
	if err := decodeBody(r, &req); err != nil {
		return 0, nil, err
	}
	res, err := h.svc.Split(id, req, requestID(r))
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, res, nil
}

// allocate handles POST /api/v1/networks/{id}/allocate.
func (h *networkHandler) allocateExec(r *http.Request) (int, any, error) {
	id, err := pathID(r)
	if err != nil {
		return 0, nil, err
	}
	req, err := decodeAllocateRequest(r)
	if err != nil {
		return 0, nil, err
	}
	n, err := h.svc.Allocate(id, req, requestID(r))
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, n, nil
}

// release handles POST /api/v1/networks/{id}/release.
func (h *networkHandler) releaseExec(r *http.Request) (int, any, error) {
	id, err := pathID(r)
	if err != nil {
		return 0, nil, err
	}
	var body map[string]any
	_ = decodeBody(r, &body) // body is optional; ignore malformed empty bodies
	n, err := h.svc.Release(id, requestID(r))
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, n, nil
}

// tree handles GET /api/v1/networks/{id}/tree.
func (h *networkHandler) tree(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	node, err := h.svc.Tree(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, node)
}

// get handles GET /api/v1/networks/{id}.
func (h *networkHandler) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	n, err := h.svc.Get(id)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}
