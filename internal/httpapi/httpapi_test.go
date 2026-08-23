package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"subnet-lifecycle/internal/domain"
	"subnet-lifecycle/internal/service"
	"subnet-lifecycle/internal/store"
)

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	st, err := store.Open(dbPath, 5000)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close(); os.Remove(dbPath) })
	return NewRouter(service.New(st, 8, 30))
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	h := newTestServer(t)
	rec := doJSON(t, h, "GET", "/healthz", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz status = %d", rec.Code)
	}
}

func TestFullLifecycleFlow(t *testing.T) {
	h := newTestServer(t)

	rec := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "192.168.0.0/24"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var root map[string]any
	json.Unmarshal(rec.Body.Bytes(), &root)
	id := int64(root["id"].(float64))

	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(id)+"/split", map[string]any{"new_prefix": 28})
	if rec.Code != http.StatusOK {
		t.Fatalf("split status = %d body=%s", rec.Code, rec.Body.String())
	}
	var splitRes struct {
		Parent   map[string]any   `json:"parent"`
		Children []map[string]any `json:"children"`
	}
	json.Unmarshal(rec.Body.Bytes(), &splitRes)
	if len(splitRes.Children) != 16 {
		t.Fatalf("children = %d", len(splitRes.Children))
	}
	childID := int64(splitRes.Children[0]["id"].(float64))

	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(childID)+"/allocate", map[string]any{"owner": "team-a"})
	if rec.Code != http.StatusOK {
		t.Fatalf("allocate status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(childID)+"/release", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("release status = %d body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, "GET", "/api/v1/networks/"+itoa64(id)+"/tree", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("tree status = %d body=%s", rec.Code, rec.Body.String())
	}
	var tree struct {
		Children []map[string]any `json:"children"`
	}
	json.Unmarshal(rec.Body.Bytes(), &tree)
	if len(tree.Children) != 16 {
		t.Fatalf("tree children = %d, want 16", len(tree.Children))
	}
}

func TestAllocateCancellationLeavesNetworkAvailable(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	st, err := store.Open(dbPath, 5000)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close(); os.Remove(dbPath) })
	svc := service.New(st, 8, 30)
	h := NewRouter(svc)

	n, err := svc.Create(service.CreateRequest{CIDR: "192.0.2.0/29"}, "setup")
	if err != nil {
		t.Fatalf("create network: %v", err)
	}
	_, allocateCountBefore, err := st.ListChangesByNetwork(n.ID, domain.ChangeFilter{Action: "allocate"}, 1, 100)
	if err != nil {
		t.Fatalf("list initial changes: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	cancelled := false
	svc.SetClock(func() time.Time {
		if !cancelled {
			cancelled = true
			cancel()
		}
		return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	})

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/networks/"+itoa64(n.ID)+"/allocate",
		strings.NewReader(`{"owner":"team-a"}`),
	).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatalf("cancelled allocation reported success: status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = doJSON(t, h, http.MethodGet, "/api/v1/networks/"+itoa64(n.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get network status = %d body=%s", rec.Code, rec.Body.String())
	}
	var current struct {
		Status domain.Status `json:"status"`
		Owner  *string       `json:"owner"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &current); err != nil {
		t.Fatalf("decode network: %v", err)
	}
	if current.Status != domain.StatusAvailable {
		t.Fatalf("network status after cancellation = %s, want %s", current.Status, domain.StatusAvailable)
	}
	if current.Owner != nil {
		t.Fatalf("network owner after cancellation = %q, want nil", *current.Owner)
	}

	_, allocateCountAfter, err := st.ListChangesByNetwork(n.ID, domain.ChangeFilter{Action: "allocate"}, 1, 100)
	if err != nil {
		t.Fatalf("list changes after cancellation: %v", err)
	}
	if allocateCountAfter != allocateCountBefore {
		t.Fatalf("allocate audit rows after cancellation = %d, want %d", allocateCountAfter, allocateCountBefore)
	}

	rec = doJSON(t, h, http.MethodPost, "/api/v1/networks/"+itoa64(n.ID)+"/allocate", map[string]any{"owner": "team-b"})
	if rec.Code != http.StatusOK {
		t.Fatalf("subsequent allocation status = %d body=%s", rec.Code, rec.Body.String())
	}
	var allocated struct {
		Status domain.Status `json:"status"`
		Owner  *string       `json:"owner"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &allocated); err != nil {
		t.Fatalf("decode subsequent allocation: %v", err)
	}
	if allocated.Status != domain.StatusAllocated {
		t.Fatalf("subsequent allocation status = %s, want %s", allocated.Status, domain.StatusAllocated)
	}
	if allocated.Owner == nil || *allocated.Owner != "team-b" {
		t.Fatalf("subsequent allocation owner = %v, want team-b", allocated.Owner)
	}
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
