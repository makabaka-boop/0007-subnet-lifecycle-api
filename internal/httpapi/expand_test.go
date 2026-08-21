package httpapi

import (
	"bytes"
	"encoding/json"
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

func TestSplitAuditDetailsMatchEachNetwork(t *testing.T) {
	h := newTestServer(t)

	type networkView struct {
		ID        int64  `json:"id"`
		CIDR      string `json:"cidr"`
		PrefixLen int    `json:"prefix_len"`
		ParentID  *int64 `json:"parent_id"`
		Status    string `json:"status"`
	}
	type changeView struct {
		NetworkID    int64  `json:"network_id"`
		Action       string `json:"action"`
		BeforeStatus string `json:"before_status"`
		AfterStatus  string `json:"after_status"`
		Detail       string `json:"detail"`
		RequestID    string `json:"request_id"`
	}
	type changesView struct {
		Items []changeView `json:"items"`
		Meta  struct {
			Total int `json:"total"`
		} `json:"meta"`
	}

	rec := doJSON(t, h, http.MethodPost, "/api/v1/networks", map[string]any{"cidr": "10.20.0.0/24"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created networkView
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}

	const splitRequestID = "split-audit-details"
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(map[string]any{"new_prefix": 26}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/networks/"+itoa64(created.ID)+"/split", &body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Request-ID", splitRequestID)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("split status = %d body=%s", rec.Code, rec.Body.String())
	}
	var split struct {
		Parent   networkView   `json:"parent"`
		Children []networkView `json:"children"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &split); err != nil {
		t.Fatalf("decode split response: %v", err)
	}
	if split.Parent.ID != created.ID || split.Parent.CIDR != "10.20.0.0/24" || split.Parent.Status != "split" {
		t.Fatalf("split parent = %+v", split.Parent)
	}
	wantCIDRs := []string{"10.20.0.0/26", "10.20.0.64/26", "10.20.0.128/26", "10.20.0.192/26"}
	if len(split.Children) != len(wantCIDRs) {
		t.Fatalf("children = %d, want %d", len(split.Children), len(wantCIDRs))
	}
	for i, child := range split.Children {
		if child.CIDR != wantCIDRs[i] || child.PrefixLen != 26 || child.Status != "available" ||
			child.ParentID == nil || *child.ParentID != created.ID {
			t.Errorf("child[%d] = %+v, want cidr=%s prefix=26 parent_id=%d status=available",
				i, child, wantCIDRs[i], created.ID)
		}
	}

	rec = doJSON(t, h, http.MethodGet, "/api/v1/changes?action=split&request_id="+splitRequestID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("all split changes status = %d body=%s", rec.Code, rec.Body.String())
	}
	var allChanges changesView
	if err := json.Unmarshal(rec.Body.Bytes(), &allChanges); err != nil {
		t.Fatalf("decode all split changes: %v", err)
	}
	if allChanges.Meta.Total != 5 || len(allChanges.Items) != 5 {
		t.Fatalf("split changes = total %d items %d, want 5", allChanges.Meta.Total, len(allChanges.Items))
	}

	networks := append([]networkView{split.Parent}, split.Children...)
	for i, network := range networks {
		network := network
		t.Run(network.CIDR, func(t *testing.T) {
			rec := doJSON(t, h, http.MethodGet,
				"/api/v1/networks/"+itoa64(network.ID)+"/changes?action=split&request_id="+splitRequestID, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("changes status = %d body=%s", rec.Code, rec.Body.String())
			}
			var changes changesView
			if err := json.Unmarshal(rec.Body.Bytes(), &changes); err != nil {
				t.Fatalf("decode changes response: %v", err)
			}
			if changes.Meta.Total != 1 || len(changes.Items) != 1 {
				t.Fatalf("changes = total %d items %d, want 1", changes.Meta.Total, len(changes.Items))
			}
			change := changes.Items[0]
			if change.NetworkID != network.ID || change.Action != "split" || change.RequestID != splitRequestID {
				t.Errorf("change identity = network_id %d action %q request_id %q", change.NetworkID, change.Action, change.RequestID)
			}

			beforeStatus, afterStatus := "", "available"
			if i == 0 {
				beforeStatus, afterStatus = "available", "split"
			}
			if change.BeforeStatus != beforeStatus || change.AfterStatus != afterStatus {
				t.Errorf("change status = %q -> %q, want %q -> %q",
					change.BeforeStatus, change.AfterStatus, beforeStatus, afterStatus)
			}

			var detail struct {
				ID        int64  `json:"id"`
				CIDR      string `json:"cidr"`
				PrefixLen int    `json:"prefix_len"`
				ParentID  *int64 `json:"parent_id"`
				Status    string `json:"status"`
				NewPrefix int    `json:"new_prefix"`
				Children  int    `json:"children"`
				Snapshot  *struct {
					ID        int64  `json:"id"`
					CIDR      string `json:"cidr"`
					PrefixLen int    `json:"prefix_len"`
					ParentID  *int64 `json:"parent_id"`
					Status    string `json:"status"`
				} `json:"snapshot"`
			}
			if err := json.Unmarshal([]byte(change.Detail), &detail); err != nil {
				t.Fatalf("detail is not valid JSON: %v; detail=%q", err, change.Detail)
			}

			if i == 0 {
				if detail.NewPrefix != 26 || detail.Children != 4 || detail.Snapshot == nil {
					t.Fatalf("parent detail = %s", change.Detail)
				}
				if detail.Snapshot.ID != network.ID || detail.Snapshot.CIDR != network.CIDR ||
					detail.Snapshot.PrefixLen != 24 || detail.Snapshot.ParentID != nil || detail.Snapshot.Status != "available" {
					t.Errorf("parent snapshot = %+v, want id=%d cidr=%s prefix=24 status=available",
						detail.Snapshot, network.ID, network.CIDR)
				}
				return
			}

			if detail.ID != network.ID || detail.CIDR != network.CIDR || detail.PrefixLen != 26 ||
				detail.ParentID == nil || *detail.ParentID != created.ID || detail.Status != "available" {
				t.Errorf("child snapshot = %s, want id=%d cidr=%s prefix=26 parent_id=%d status=available",
					change.Detail, network.ID, network.CIDR, created.ID)
			}
		})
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
