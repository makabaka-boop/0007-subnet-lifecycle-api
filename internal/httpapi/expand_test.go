package httpapi

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"subnet-lifecycle/internal/domain"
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

func TestSummaryReadsDoNotAccumulateAcrossRequests(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "summary.db")
	st, err := store.Open(dbPath, 5000)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		_ = st.Close()
		_ = os.Remove(dbPath)
	})

	svc := service.New(st, 8, 30)
	api := NewRouter(svc)
	summaryHandler := &networkHandler{svc: svc}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/summary" {
			summaryHandler.summary(w, r)
			return
		}
		api.ServeHTTP(w, r)
	})

	rec := doJSON(t, h, http.MethodPost, "/api/v1/networks", map[string]any{"cidr": "10.0.0.0/24"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var root domain.Network
	if err := json.Unmarshal(rec.Body.Bytes(), &root); err != nil {
		t.Fatalf("decode created root: %v", err)
	}

	first := readSummary(t, h)
	wantFirst := domain.Summary{
		Total:     1,
		Available: 1,
		Free:      1,
		ByDepth: []domain.DepthBucket{
			{Depth: 0, Total: 1, Available: 1},
		},
		ByPrefix: []domain.PrefixBucket{
			{PrefixLen: 24, Total: 1, Available: 1},
		},
	}
	assertSummary(t, "first GET /api/v1/summary", first, wantFirst)

	rec = doJSON(t, h, http.MethodPost, "/api/v1/networks/"+itoa64(root.ID)+"/split", map[string]any{"new_prefix": 28})
	if rec.Code != http.StatusOK {
		t.Fatalf("split status = %d body=%s", rec.Code, rec.Body.String())
	}
	var split service.SplitResult
	if err := json.Unmarshal(rec.Body.Bytes(), &split); err != nil {
		t.Fatalf("decode split result: %v", err)
	}
	if len(split.Children) != 16 {
		t.Fatalf("split children = %d, want 16", len(split.Children))
	}

	rec = doJSON(t, h, http.MethodPost, "/api/v1/networks/"+itoa64(split.Children[0].ID)+"/allocate", map[string]any{"owner": "team-a"})
	if rec.Code != http.StatusOK {
		t.Fatalf("allocate status = %d body=%s", rec.Code, rec.Body.String())
	}

	wantAfterMutation := domain.Summary{
		Total:       17,
		Available:   15,
		Allocated:   1,
		Split:       1,
		Occupied:    1,
		Free:        15,
		Utilization: 1.0 / 17.0,
		ByDepth: []domain.DepthBucket{
			{Depth: 0, Total: 1, Split: 1},
			{Depth: 1, Total: 16, Available: 15, Allocated: 1},
		},
		ByPrefix: []domain.PrefixBucket{
			{PrefixLen: 28, Total: 16, Available: 15, Allocated: 1},
			{PrefixLen: 24, Total: 1, Split: 1},
		},
	}
	second := readSummary(t, h)
	assertSummary(t, "second GET /api/v1/summary", second, wantAfterMutation)

	third := readSummary(t, h)
	assertSummary(t, "third GET /api/v1/summary", third, wantAfterMutation)
}

func readSummary(t *testing.T, h http.Handler) domain.Summary {
	t.Helper()
	rec := doJSON(t, h, http.MethodGet, "/api/v1/summary", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/summary status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got domain.Summary
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode GET /api/v1/summary: %v", err)
	}
	return got
}

func assertSummary(t *testing.T, request string, got, want domain.Summary) {
	t.Helper()
	if got.Total != want.Total || got.Available != want.Available ||
		got.Reserved != want.Reserved || got.Allocated != want.Allocated ||
		got.Split != want.Split || got.Occupied != want.Occupied || got.Free != want.Free {
		t.Errorf("%s counts = total:%d available:%d reserved:%d allocated:%d split:%d occupied:%d free:%d; want total:%d available:%d reserved:%d allocated:%d split:%d occupied:%d free:%d",
			request, got.Total, got.Available, got.Reserved, got.Allocated, got.Split, got.Occupied, got.Free,
			want.Total, want.Available, want.Reserved, want.Allocated, want.Split, want.Occupied, want.Free)
	}
	if math.Abs(got.Utilization-want.Utilization) > 1e-12 {
		t.Errorf("%s utilization = %.15f, want %.15f", request, got.Utilization, want.Utilization)
	}
	if !reflect.DeepEqual(got.ByDepth, want.ByDepth) {
		t.Errorf("%s by_depth = %+v, want %+v", request, got.ByDepth, want.ByDepth)
	}
	if !reflect.DeepEqual(got.ByPrefix, want.ByPrefix) {
		t.Errorf("%s by_prefix = %+v, want %+v", request, got.ByPrefix, want.ByPrefix)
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
