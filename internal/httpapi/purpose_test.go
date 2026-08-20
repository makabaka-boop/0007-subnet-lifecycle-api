package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
)

// netResp is a minimal projection of the network JSON shape so the purpose
// field can be asserted precisely: a nil *string means the JSON field was
// either absent or null, while a non-nil pointer means it was serialized to a
// string value (empty or not).
type netResp struct {
	ID      int64   `json:"id"`
	CIDR    string  `json:"cidr"`
	Status  string  `json:"status"`
	Purpose *string `json:"purpose"`
}

func TestPurposeNullAfterCreate(t *testing.T) {
	h := newTestServer(t)

	rec := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "10.0.0.0/24"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created netResp
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}

	// The create response itself must not invent an empty-string purpose.
	if created.Purpose != nil {
		t.Errorf("create response purpose = %q, want nil", *created.Purpose)
	}

	// GET must report the unset purpose as null/absent, not "".
	rec = doJSON(t, h, "GET", "/api/v1/networks/"+itoa64(created.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got netResp
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode get: %v", err)
	}
	if got.Purpose != nil {
		t.Errorf("GET purpose after create = %q, want nil", *got.Purpose)
	}

	// List must agree with Get.
	rec = doJSON(t, h, "GET", "/api/v1/networks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d body=%s", rec.Code, rec.Body.String())
	}
	var list struct {
		Items []netResp `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	for _, it := range list.Items {
		if it.ID == created.ID && it.Purpose != nil {
			t.Errorf("List purpose after create = %q, want nil", *it.Purpose)
		}
	}

	// Allocating without a purpose must not retain the empty-string pointer
	// the store produced while scanning the NULL column.
	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(created.ID)+"/allocate", map[string]any{"owner": "team-a"})
	if rec.Code != http.StatusOK {
		t.Fatalf("allocate status = %d body=%s", rec.Code, rec.Body.String())
	}
	var alloc netResp
	if err := json.Unmarshal(rec.Body.Bytes(), &alloc); err != nil {
		t.Fatalf("decode allocate: %v", err)
	}
	if alloc.Purpose != nil {
		t.Errorf("allocate-without-purpose response purpose = %q, want nil", *alloc.Purpose)
	}
}

func TestPurposeClearedAfterRelease(t *testing.T) {
	h := newTestServer(t)

	rec := doJSON(t, h, "POST", "/api/v1/networks", map[string]any{"cidr": "10.0.0.0/24"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}
	var created netResp
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}

	const purpose = "web-frontend"
	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(created.ID)+"/allocate", map[string]any{"owner": "team-a", "purpose": purpose})
	if rec.Code != http.StatusOK {
		t.Fatalf("allocate status = %d body=%s", rec.Code, rec.Body.String())
	}
	var alloc netResp
	if err := json.Unmarshal(rec.Body.Bytes(), &alloc); err != nil {
		t.Fatalf("decode allocate: %v", err)
	}
	if alloc.Purpose == nil || *alloc.Purpose != purpose {
		t.Fatalf("allocate purpose = %v, want %q", alloc.Purpose, purpose)
	}

	rec = doJSON(t, h, "POST", "/api/v1/networks/"+itoa64(created.ID)+"/release", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("release status = %d body=%s", rec.Code, rec.Body.String())
	}

	// After release the database column is NULL, so Get and List must report
	// a null/absent purpose rather than an empty string.
	rec = doJSON(t, h, "GET", "/api/v1/networks/"+itoa64(created.ID), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get-after-release status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got netResp
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode get-after-release: %v", err)
	}
	if got.Purpose != nil {
		t.Errorf("GET purpose after release = %q, want nil", *got.Purpose)
	}

	rec = doJSON(t, h, "GET", "/api/v1/networks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list-after-release status = %d body=%s", rec.Code, rec.Body.String())
	}
	var list struct {
		Items []netResp `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list-after-release: %v", err)
	}
	for _, it := range list.Items {
		if it.ID == created.ID && it.Purpose != nil {
			t.Errorf("List purpose after release = %q, want nil", *it.Purpose)
		}
	}
}
