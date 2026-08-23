package httpapi

import (
	"net/http"
)

// healthResponse is the extended health payload including dependency checks.
type healthResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
	Ready  bool              `json:"ready"`
}

// health handles GET /healthz with a SQLite ping dependency check.
func (h *networkHandler) health(w http.ResponseWriter, r *http.Request) {
	checks := map[string]string{}
	ready := true

	if err := h.svc.Store().Ping(); err != nil {
		checks["sqlite"] = "down: " + err.Error()
		ready = false
	} else {
		checks["sqlite"] = "up"
	}

	status := "ok"
	code := http.StatusOK
	if !ready {
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, healthResponse{Status: status, Checks: checks, Ready: ready})
}
