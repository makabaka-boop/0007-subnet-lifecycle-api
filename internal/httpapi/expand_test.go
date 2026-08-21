package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"subnet-lifecycle/internal/service"
	"subnet-lifecycle/internal/store"
)

func TestListEndpoint(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "10.0.0.0/24"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d", rec.Code)
	}

	rec = doJSON(t, h, "GET", "/api/v1/networks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d body=%s", rec.Code, rec.Body.String())
	}
	var res struct {
		Items []map[string]any `json:"items"`
		Meta  map[string]any   `json:"meta"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Meta["total"].(float64) != 1 {
		t.Fatalf("list = %s", rec.Body.String())
	}
}

func TestSummaryEndpoint(t *testing.T) {
	h := newTestServer(t)
	doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "10.0.0.0/24"})
	rec := doJSON(t, h, "GET", "/api/v1/networks/summary", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("summary = %d body=%s", rec.Code, rec.Body.String())
	}
	var sum map[string]any
	json.Unmarshal(rec.Body.Bytes(), &sum)
	if sum["total"].(float64) != 1 {
		t.Fatalf("summary = %s", rec.Body.String())
	}
}

func TestDryRunEndpoints(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, "POST", "/api/v1/networks/dry-run", map[string]any{"cidr": "10.0.0.0/24"})
	if rec.Code != http.StatusOK {
		t.Fatalf("dry-run create = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "GET", "/api/v1/networks", nil)
	var res struct {
		Meta map[string]any `json:"meta"`
	}
	json.Unmarshal(rec.Body.Bytes(), &res)
	if res.Meta["total"].(float64) != 0 {
		t.Fatalf("dry-run should not persist")
	}
}

func TestAllocateDryRunUsesRequestContextAndReleasesSnapshot(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir+"/test.db", 5000)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	h := NewRouter(service.New(st, 8, 30))

	create := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "10.0.0.0/24"})
	if create.Code != http.StatusCreated {
		t.Fatalf("create = %d body=%s", create.Code, create.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}

	// Capacity, lifecycle state, and expiry validation must remain visible at
	// the API boundary with their documented business errors.
	rec := doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(created.ID)+"/allocate-dry-run", map[string]any{
		"owner":              "team-a",
		"requested_capacity": 300,
	})
	assertDryRunError(t, rec, http.StatusConflict, "capacity_exceeded")

	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(created.ID)+"/allocate-dry-run", map[string]any{
		"owner":        "team-b",
		"reserve_only": true,
		"expires_at":   time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano),
	})
	assertDryRunError(t, rec, http.StatusBadRequest, "invalid_prefix")

	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(created.ID)+"/allocate", map[string]any{"owner": "team-a"})
	if rec.Code != http.StatusOK {
		t.Fatalf("allocate = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(created.ID)+"/allocate-dry-run", map[string]any{
		"owner": "team-b",
	})
	assertDryRunError(t, rec, http.StatusConflict, "invalid_state")

	// Recreate an available network for the successful preview required by the
	// request, then verify its response and that no allocation was persisted.
	create = doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "10.0.1.0/24"})
	if create.Code != http.StatusCreated {
		t.Fatalf("second create = %d body=%s", create.Code, create.Body.String())
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode second create response: %v", err)
	}

	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(created.ID)+"/allocate-dry-run", map[string]any{
		"owner":              "team-a",
		"requested_capacity": 1,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("allocate dry-run = %d body=%s", rec.Code, rec.Body.String())
	}
	var preview struct {
		Status    string  `json:"status"`
		Owner     *string `json:"owner"`
		Capacity  int64   `json:"capacity"`
		ExpiresAt *string `json:"expires_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode dry-run response: %v", err)
	}
	if preview.Status != "allocated" || preview.Owner == nil || *preview.Owner != "team-a" || preview.Capacity != 254 || preview.ExpiresAt != nil {
		t.Fatalf("unexpected dry-run preview: %s", rec.Body.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	var persistedStatus string
	var count int
	if err := st.DB().QueryRowContext(ctx,
		"SELECT status, (SELECT COUNT(*) FROM networks) FROM networks WHERE id = ?", created.ID).
		Scan(&persistedStatus, &count); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("database connection remained occupied after successful dry-run: %v", err)
		}
		t.Fatalf("database read after dry-run: %v", err)
	}
	if persistedStatus != "available" {
		t.Fatalf("dry-run persisted status = %q, want available", persistedStatus)
	}
	if count != 2 {
		t.Fatalf("network count = %d, want 2", count)
	}
}

func assertDryRunError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("dry-run error status = %d, want %d body=%s", rec.Code, wantStatus, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode dry-run error: %v", err)
	}
	if body.Code != wantCode {
		t.Fatalf("dry-run error code = %q, want %q", body.Code, wantCode)
	}
}

func TestChangesEndpoints(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "192.168.0.0/24"})
	var root map[string]any
	json.Unmarshal(rec.Body.Bytes(), &root)
	id := int64(root["id"].(float64))

	rec = doJSON(t, h, "GET", "/api/v1/networks/"+itoa64(id)+"/changes", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("changes = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, h, "GET", "/api/v1/changes", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("all changes = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestIdempotentCreateReplay(t *testing.T) {
	h := newTestServer(t)

	req := func(rid string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(map[string]any{"cidr": "10.0.0.0/24"})
		r := httptest.NewRequest("POST", "/api/v1/networks", &buf)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Request-ID", rid)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}

	first := req("idem-1")
	if first.Code != http.StatusCreated {
		t.Fatalf("first = %d body=%s", first.Code, first.Body.String())
	}

	second := req("idem-1")
	if second.Code != http.StatusCreated {
		t.Fatalf("second = %d body=%s", second.Code, second.Body.String())
	}
	if second.Body.String() != first.Body.String() {
		t.Fatalf("replay body mismatch:\nfirst=%s\nsecond=%s", first.Body.String(), second.Body.String())
	}

	rec := doJSON(t, h, "GET", "/api/v1/networks", nil)
	var res struct {
		Meta map[string]any `json:"meta"`
	}
	json.Unmarshal(rec.Body.Bytes(), &res)
	if res.Meta["total"].(float64) != 1 {
		t.Fatalf("expected 1 network, got %v", res.Meta["total"])
	}
}

func TestHealthPing(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, "GET", "/healthz", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("health = %d", rec.Code)
	}
	var hres struct {
		Status string            `json:"status"`
		Checks map[string]string `json:"checks"`
		Ready  bool              `json:"ready"`
	}
	json.Unmarshal(rec.Body.Bytes(), &hres)
	if hres.Status != "ok" || !hres.Ready || hres.Checks["sqlite"] != "up" {
		t.Fatalf("health = %s", rec.Body.String())
	}
}

func TestTraceMiddlewareSetsRequestID(t *testing.T) {
	h := newTestServer(t)
	r := httptest.NewRequest("GET", "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected X-Request-ID response header")
	}
}

func TestGetSingleNetwork(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "10.0.0.0/24", "name": "core"})
	var root map[string]any
	json.Unmarshal(rec.Body.Bytes(), &root)
	id := int64(root["id"].(float64))

	rec = doJSON(t, h, "GET", "/api/v1/networks/"+itoa64(id), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d body=%s", rec.Code, rec.Body.String())
	}
	var got map[string]any
	json.Unmarshal(rec.Body.Bytes(), &got)
	if got["cidr"] != "10.0.0.0/24" {
		t.Fatalf("get = %s", rec.Body.String())
	}

	// Missing id -> 404.
	rec = doJSON(t, h, "GET", "/api/v1/networks/99999", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing get = %d", rec.Code)
	}
}
