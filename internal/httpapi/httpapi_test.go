package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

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

func TestAllocateReserveOnlyWithoutExpiryPersistsReservedNetwork(t *testing.T) {
	h := newTestServer(t)

	rec := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "198.51.100.0/24"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.ID == 0 {
		t.Fatal("create response did not include a network id")
	}

	path := "/api/v1/networks/" + itoa64(created.ID) + "/allocate"
	rec = doJSON(t, h, "POST", path, map[string]any{
		"owner":        "team-a",
		"reserve_only": true,
	})
	if rec.Code == http.StatusInternalServerError {
		var errBody struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatalf("decode HTTP 500 response: %v", err)
		}
		if errBody.Code != "internal" {
			t.Fatalf("HTTP 500 error code = %q, want internal", errBody.Code)
		}
		t.Fatalf("allocate status = %d, want %d", rec.Code, http.StatusOK)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("allocate status = %d body=%s", rec.Code, rec.Body.String())
	}

	var allocated struct {
		ID        int64   `json:"id"`
		Status    string  `json:"status"`
		Owner     string  `json:"owner"`
		ExpiresAt *string `json:"expires_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &allocated); err != nil {
		t.Fatalf("decode allocate response: %v", err)
	}
	if allocated.ID != created.ID || allocated.Status != "reserved" || allocated.Owner != "team-a" {
		t.Fatalf("allocate response = %+v, want reserved network owned by team-a", allocated)
	}
	if allocated.ExpiresAt != nil {
		t.Fatalf("allocate response expires_at = %q, want empty", *allocated.ExpiresAt)
	}

	rec = doJSON(t, h, "GET", "/api/v1/networks/"+itoa64(created.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d body=%s", rec.Code, rec.Body.String())
	}
	var persisted struct {
		Status    string  `json:"status"`
		Owner     string  `json:"owner"`
		ExpiresAt *string `json:"expires_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &persisted); err != nil {
		t.Fatalf("decode get response: %v", err)
	}
	if persisted.Status != "reserved" || persisted.Owner != "team-a" {
		t.Fatalf("persisted network = %+v, want reserved network owned by team-a", persisted)
	}
	if persisted.ExpiresAt != nil {
		t.Fatalf("persisted expires_at = %q, want empty", *persisted.ExpiresAt)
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
