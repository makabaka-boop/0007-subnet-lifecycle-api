package service

import (
	"encoding/json"
	"testing"
)

// TestAllocateChangeLogSnapshotOwnerMatchesAfter exercises the real write
// path allocate(team-x) -> release -> allocate(team-y) and then inspects the
// persisted change_log.detail. The snapshot embedded in each allocate record's
// detail must reflect the post-allocation owner (the same value as owner_after),
// because it captures the resulting state of the network, not the pre-mutation
// owner.
func TestAllocateChangeLogSnapshotOwnerMatchesAfter(t *testing.T) {
	svc, _ := newTestService(t)

	root, err := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "r1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if _, err := svc.Allocate(root.ID, AllocateRequest{Owner: "team-x"}, "r2"); err != nil {
		t.Fatalf("allocate team-x: %v", err)
	}
	if _, err := svc.Release(root.ID, "r3"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := svc.Allocate(root.ID, AllocateRequest{Owner: "team-y"}, "r4"); err != nil {
		t.Fatalf("allocate team-y: %v", err)
	}

	res, err := svc.ForNetwork(root.ID, ChangesRequest{})
	if err != nil {
		t.Fatalf("changes: %v", err)
	}

	allocations := 0
	for _, c := range res.Items {
		if c.Action != "allocate" {
			continue
		}
		allocations++
		var detail struct {
			Snapshot map[string]any `json:"snapshot"`
		}
		if err := json.Unmarshal([]byte(c.Detail), &detail); err != nil {
			t.Fatalf("decode allocate detail %q: %v", c.Detail, err)
		}
		snapOwner, _ := detail.Snapshot["owner"].(string)
		after := ""
		if c.OwnerAfter != nil {
			after = *c.OwnerAfter
		}
		if snapOwner != after {
			t.Errorf("allocate detail snapshot.owner = %q, owner_after = %q (detail=%s)",
				snapOwner, after, c.Detail)
		}
	}
	if allocations != 2 {
		t.Fatalf("expected 2 allocate change rows, got %d", allocations)
	}
}

// TestReleaseReturnedNetworkSnapshotNotStale ensures that after a Release the
// returned Network value is decoupled from its pre-release owner: clearing
// n.Owner must also mean a later n.Snapshot() no longer yields the old owner.
func TestReleaseReturnedNetworkSnapshotNotStale(t *testing.T) {
	svc, _ := newTestService(t)

	root, err := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "r1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.Allocate(root.ID, AllocateRequest{Owner: "team-x"}, "r2"); err != nil {
		t.Fatalf("allocate: %v", err)
	}

	released, err := svc.Release(root.ID, "r3")
	if err != nil {
		t.Fatalf("release: %v", err)
	}

	if released.Owner != nil {
		t.Fatalf("released network owner = %q, want nil", *released.Owner)
	}
	if snap := released.Snapshot(); snap["owner"] != nil {
		t.Errorf("released network snapshot owner = %v, want nil (stale cached owner leaked)", snap["owner"])
	}
}