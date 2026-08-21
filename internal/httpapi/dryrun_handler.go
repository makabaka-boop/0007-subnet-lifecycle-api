package httpapi

import (
	"net/http"

	"subnet-lifecycle/internal/service"
)

// dryRunCreate handles POST /api/v1/networks/dry-run: full create validation
// without persisting.
func (h *networkHandler) dryRunCreate(w http.ResponseWriter, r *http.Request) {
	var req service.CreateRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, err)
		return
	}
	n, err := h.svc.DryRunCreate(req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

// dryRunAllocate handles POST /api/v1/networks/{id}/allocate-dry-run: full
// allocate validation without persisting or recording a change log.
func (h *networkHandler) dryRunAllocate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req service.AllocateRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, err)
		return
	}
	n, err := h.svc.DryRunAllocate(r.Context(), id, req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}
