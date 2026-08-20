package httpapi

import (
	"net/http"

	"subnet-lifecycle/internal/service"
)

// NewRouter builds the HTTP handler with all API routes wired to the service.
func NewRouter(svc *service.Service) http.Handler {
	mux := http.NewServeMux()

	nh := &networkHandler{svc: svc}
	mux.HandleFunc("GET /healthz", nh.health)

	mux.HandleFunc("GET /api/v1/networks", nh.list)
	mux.HandleFunc("GET /api/v1/networks/summary", nh.summary)
	mux.HandleFunc("GET /api/v1/networks/{id}", nh.get)
	mux.HandleFunc("GET /api/v1/networks/{id}/tree", nh.tree)
	mux.HandleFunc("GET /api/v1/networks/{id}/changes", nh.changes)
	mux.HandleFunc("GET /api/v1/changes", nh.allChanges)

	mux.HandleFunc("POST /api/v1/networks",
		idempotentWrite(svc, "create", nh.createExec))
	mux.HandleFunc("POST /api/v1/networks/dry-run", nh.dryRunCreate)
	mux.HandleFunc("POST /api/v1/networks/{id}/split",
		idempotentWrite(svc, "split", nh.splitExec))
	mux.HandleFunc("POST /api/v1/networks/{id}/allocate",
		idempotentWrite(svc, "allocate", nh.allocateExec))
	mux.HandleFunc("POST /api/v1/networks/{id}/allocate-dry-run", nh.dryRunAllocate)
	mux.HandleFunc("POST /api/v1/networks/{id}/release",
		idempotentWrite(svc, "release", nh.releaseExec))

	return recoverMiddleware(traceMiddleware(logMiddleware(mux)))
}
