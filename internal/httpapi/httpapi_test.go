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

func TestAllocatePurposePreservedInChanges(t *testing.T) {
	h := newTestServer(t)

	// Create 10.0.0.0/24.
	rec := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "10.0.0.0/24"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var root map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &root); err != nil {
		t.Fatalf("unmarshal create: %v", err)
	}
	id := int64(root["id"].(float64))

	// Allocate with a non-empty purpose.
	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(id)+"/allocate",
		map[string]any{"owner": "alice", "purpose": "staging"})
	if rec.Code != http.StatusOK {
		t.Fatalf("allocate status = %d body=%s", rec.Code, rec.Body.String())
	}

	// The networks row purpose column must remain "staging".
	rec = doJSON(t, h, "GET", "/api/v1/networks/"+itoa64(id), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d body=%s", rec.Code, rec.Body.String())
	}
	var net struct {
		Purpose *string `json:"purpose"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &net); err != nil {
		t.Fatalf("unmarshal get: %v", err)
	}
	if net.Purpose == nil || *net.Purpose != "staging" {
		t.Fatalf("networks.purpose = %v, want staging", net.Purpose)
	}

	// The allocate change log detail must also keep the original purpose.
	rec = doJSON(t, h, "GET", "/api/v1/networks/"+itoa64(id)+"/changes?action=allocate", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("changes status = %d body=%s", rec.Code, rec.Body.String())
	}
	var changes struct {
		Items []struct {
			Action string `json:"action"`
			Detail string `json:"detail"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &changes); err != nil {
		t.Fatalf("unmarshal changes: %v", err)
	}
	if len(changes.Items) == 0 {
		t.Fatalf("no allocate change log found; body=%s", rec.Body.String())
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(changes.Items[0].Detail), &detail); err != nil {
		t.Fatalf("unmarshal detail %q: %v", changes.Items[0].Detail, err)
	}
	if detail["purpose"] != "staging" {
		t.Fatalf("change_log.detail.purpose = %v, want staging; detail=%s", detail["purpose"], changes.Items[0].Detail)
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
