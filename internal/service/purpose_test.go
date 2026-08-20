package service

import (
	"encoding/json"
	"testing"
)

// TestChangeLogDetailPurposeNull checks that the change-log detail written for
// a network created without a purpose records an unset purpose as JSON null,
// mirroring the real database state, instead of being coerced to "".
func TestChangeLogDetailPurposeNull(t *testing.T) {
	svc, _ := newTestService(t)

	root, err := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "r1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	res, err := svc.ForNetwork(root.ID, ChangesRequest{})
	if err != nil {
		t.Fatalf("changes: %v", err)
	}

	found := false
	for _, c := range res.Items {
		if c.Action != "create" {
			continue
		}
		found = true
		var detail map[string]any
		if err := json.Unmarshal([]byte(c.Detail), &detail); err != nil {
			t.Fatalf("decode create detail %q: %v", c.Detail, err)
		}
		// The create snapshot carries the purpose field verbatim. An unset
		// purpose must serialize to null, not the empty string.
		if p, ok := detail["purpose"]; ok && p != nil {
			t.Errorf("create change-log detail purpose = %v, want null", p)
		}
	}
	if !found {
		t.Fatal("no create change-log entry found")
	}
}
