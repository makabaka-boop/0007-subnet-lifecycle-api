package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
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

func TestSplitLargeBatchResponseAndIdempotentReplay(t *testing.T) {
	h := newTestServer(t)

	created := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "10.20.0.0/24"})
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", created.Code, created.Body.String())
	}
	var root struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &root); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if root.ID == 0 {
		t.Fatalf("create response has zero id: %s", created.Body.String())
	}

	split := func() *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if err := json.NewEncoder(&buf).Encode(map[string]any{"new_prefix": 30}); err != nil {
			t.Fatalf("encode split request: %v", err)
		}
		req := httptest.NewRequest("POST", "/api/v1/networks/"+itoa64(root.ID)+"/split", &buf)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Request-ID", "split-large-batch")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	first := split()
	if first.Code != http.StatusOK {
		t.Fatalf("first split status = %d body=%s", first.Code, first.Body.String())
	}
	var firstBody struct {
		Children []struct {
			ID   int64  `json:"id"`
			CIDR string `json:"cidr"`
		} `json:"children"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &firstBody); err != nil {
		t.Fatalf("decode first split response: %v", err)
	}
	if len(firstBody.Children) != 64 {
		t.Fatalf("first split children = %d, want 64", len(firstBody.Children))
	}
	seenIDs := make(map[int64]struct{}, len(firstBody.Children))
	seenCIDRs := make(map[string]struct{}, len(firstBody.Children))
	for i, child := range firstBody.Children {
		if child.ID == 0 {
			t.Fatalf("first split child %d has zero id", i)
		}
		if _, duplicate := seenIDs[child.ID]; duplicate {
			t.Fatalf("first split child id %d is duplicated", child.ID)
		}
		seenIDs[child.ID] = struct{}{}

		expectedCIDR := fmt.Sprintf("10.20.0.%d/30", i*4)
		if child.CIDR != expectedCIDR {
			t.Fatalf("first split child %d cidr = %q, want %q", i, child.CIDR, expectedCIDR)
		}
		if _, duplicate := seenCIDRs[child.CIDR]; duplicate {
			t.Fatalf("first split child cidr %q is duplicated", child.CIDR)
		}
		seenCIDRs[child.CIDR] = struct{}{}
	}

	second := split()
	if second.Code != http.StatusOK {
		t.Fatalf("replayed split status = %d body=%s", second.Code, second.Body.String())
	}
	if second.Body.String() != first.Body.String() {
		t.Fatalf("replayed split body differs from first response:\nfirst=%s\nreplay=%s", first.Body.String(), second.Body.String())
	}
	var replayBody struct {
		Children []struct {
			ID   int64  `json:"id"`
			CIDR string `json:"cidr"`
		} `json:"children"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &replayBody); err != nil {
		t.Fatalf("decode replayed split response: %v", err)
	}
	if len(replayBody.Children) != 64 {
		t.Fatalf("replayed split children = %d, want 64", len(replayBody.Children))
	}
	seenReplayIDs := make(map[int64]struct{}, len(replayBody.Children))
	for i, child := range replayBody.Children {
		if child.ID == 0 || child.CIDR != fmt.Sprintf("10.20.0.%d/30", i*4) {
			t.Fatalf("replayed split child %d = id %d cidr %q", i, child.ID, child.CIDR)
		}
		if _, duplicate := seenReplayIDs[child.ID]; duplicate {
			t.Fatalf("replayed split child id %d is duplicated", child.ID)
		}
		seenReplayIDs[child.ID] = struct{}{}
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
