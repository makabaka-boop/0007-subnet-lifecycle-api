package service

import (
	"testing"
	"time"

	"subnet-lifecycle/internal/domain"
)

func TestListFilterAndPagination(t *testing.T) {
	svc, _ := newTestService(t)
	a, _ := svc.Create(CreateRequest{CIDR: "10.0.0.0/24", Name: strptr("a")}, "r1")
	if err := mustAllocate(svc, a.ID); err != nil {
		t.Fatal(err)
	}
	b, _ := svc.Create(CreateRequest{CIDR: "10.0.1.0/24", Name: strptr("b")}, "r2")

	// Filter by status available returns only b.
	res, err := svc.List(ListRequest{NetworkFilter: domain.NetworkFilter{Status: domain.StatusAvailable}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Meta.Total != 1 || len(res.Items) != 1 || res.Items[0].ID != b.ID {
		t.Fatalf("available filter = %+v", res)
	}

	// Filter by cidr substring.
	res, err = svc.List(ListRequest{NetworkFilter: domain.NetworkFilter{CIDR: "10.0.1"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Meta.Total != 1 || res.Items[0].CIDR != "10.0.1.0/24" {
		t.Fatalf("cidr filter = %+v", res)
	}

	// Pagination: page size 1, page 2.
	res, err = svc.List(ListRequest{Pagination: domain.Pagination{Page: 2, PageSize: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Meta.Total != 2 || len(res.Items) != 1 {
		t.Fatalf("pagination = %+v", res)
	}
}

func TestListInvalidStatus(t *testing.T) {
	svc, _ := newTestService(t)
	_, err := svc.List(ListRequest{NetworkFilter: domain.NetworkFilter{Status: "bogus"}})
	if domain.AsError(err).Code != domain.CodeInvalidQuery {
		t.Fatalf("expected invalid_query, got %v", err)
	}
}

func TestChanges(t *testing.T) {
	svc, _ := newTestService(t)
	root, _ := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "rid-create")
	res, _ := svc.Split(root.ID, SplitRequest{NewPrefix: 28}, "rid-split")
	child := res.Children[0]

	cl, err := svc.ForNetwork(root.ID, ChangesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	// root has 2 entries: create + split (parent).
	if cl.Meta.Total != 2 {
		t.Fatalf("root changes = %d, want 2", cl.Meta.Total)
	}

	all, err := svc.All(ChangesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if all.Meta.Total != 2+len(res.Children) {
		t.Fatalf("all changes = %d, want %d", all.Meta.Total, 2+len(res.Children))
	}
	_ = child

	// Filter by action=create.
	all, _ = svc.All(ChangesRequest{ChangeFilter: domain.ChangeFilter{Action: "create"}})
	if all.Meta.Total != 1 {
		t.Fatalf("create filter = %d, want 1", all.Meta.Total)
	}
}

func TestDryRunCreateAndAllocate(t *testing.T) {
	svc, _ := newTestService(t)
	n, err := svc.DryRunCreate(CreateRequest{CIDR: "10.0.0.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if n.CIDR != "10.0.0.0/24" || n.Status != domain.StatusAvailable {
		t.Fatalf("dryrun create = %+v", n)
	}
	// Nothing persisted.
	if all, _ := svc.List(ListRequest{}); all.Meta.Total != 0 {
		t.Fatalf("dryrun should not persist, got %d", all.Meta.Total)
	}

	// Invalid dry run is rejected.
	if _, err := svc.DryRunCreate(CreateRequest{CIDR: "999.0.0.0/8"}); err == nil {
		t.Fatal("expected invalid cidr error")
	}
}

func TestSummary(t *testing.T) {
	svc, _ := newTestService(t)
	root, _ := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "r1")
	res, _ := svc.Split(root.ID, SplitRequest{NewPrefix: 28}, "r2")
	if err := mustAllocate(svc, res.Children[0].ID); err != nil {
		t.Fatal(err)
	}

	sum, err := svc.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if sum.Total != 1+16 {
		t.Fatalf("total = %d, want 17", sum.Total)
	}
	if sum.Allocated != 1 {
		t.Fatalf("allocated = %d, want 1", sum.Allocated)
	}
	if sum.Split != 1 {
		t.Fatalf("split = %d, want 1", sum.Split)
	}
	if len(sum.ByDepth) != 2 {
		t.Fatalf("by_depth len = %d, want 2", len(sum.ByDepth))
	}
	if len(sum.ByPrefix) != 2 {
		t.Fatalf("by_prefix len = %d, want 2", len(sum.ByPrefix))
	}
}

func TestReapExpiredReservation(t *testing.T) {
	svc, _ := newTestService(t)
	root, _ := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "r1")
	res, _ := svc.Split(root.ID, SplitRequest{NewPrefix: 28}, "r2")
	child := res.Children[0]

	future := time.Now().UTC().Add(time.Hour)
	if _, err := svc.Allocate(child.ID, AllocateRequest{
		Owner: "team", ReserveOnly: true, ExpiresAt: &future,
	}, "r3"); err != nil {
		t.Fatal(err)
	}

	// Advance the clock past expiry.
	svc.SetClock(func() time.Time { return time.Now().UTC().Add(2 * time.Hour) })

	n, err := svc.ReapExpired()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("reaped = %d, want 1", n)
	}

	got, _ := svc.Store().GetNetworkByID(child.ID)
	if got.Status != domain.StatusAvailable {
		t.Fatalf("status after reap = %s, want available", got.Status)
	}
	if got.ExpiresAt != nil {
		t.Fatalf("expires_at should be cleared, got %v", got.ExpiresAt)
	}
}

func TestIdempotencyReplay(t *testing.T) {
	svc, _ := newTestService(t)
	// First recording.
	if err := svc.RecordIdempotent("req-1", "create", 201, []byte(`{"id":1}`)); err != nil {
		t.Fatal(err)
	}
	replay, ok, err := svc.CheckIdempotent("req-1", "create")
	if err != nil || !ok {
		t.Fatalf("expected hit, ok=%v err=%v", ok, err)
	}
	if replay.StatusCode != 201 || string(replay.Body) != `{"id":1}` {
		t.Fatalf("replay = %+v", replay)
	}

	// Different action with same id is a miss.
	if _, ok, _ := svc.CheckIdempotent("req-1", "split"); ok {
		t.Fatal("expected miss for different action")
	}

	// Empty id never replays.
	if _, ok, _ := svc.CheckIdempotent("", "create"); ok {
		t.Fatal("expected miss for empty id")
	}
}

func mustAllocate(svc *Service, id int64) error {
	_, err := svc.Allocate(id, AllocateRequest{Owner: "team"}, "r")
	return err
}

func strptr(s string) *string { return &s }

func TestCrossParentOverlapRejected(t *testing.T) {
	svc, _ := newTestService(t)
	// Two independent roots that partially overlap should be rejected even
	// though they are not siblings.
	if _, err := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "r1"); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Create(CreateRequest{CIDR: "10.0.0.128/25"}, "r2")
	if domain.AsError(err).Code != domain.CodeNetworkOverlap {
		t.Fatalf("expected network_overlap, got %v", err)
	}
}

func TestCrossParentNestedOverlapRejected(t *testing.T) {
	svc, _ := newTestService(t)
	// Root /16, then a child /24 of it. A second root /24 covering the same
	// space as the child must be rejected (overlap with a non-ancestor).
	if _, err := svc.Create(CreateRequest{CIDR: "10.0.0.0/16"}, "r1"); err != nil {
		t.Fatal(err)
	}
	all, _ := svc.List(ListRequest{})
	parent := all.Items[0]
	pid := parent.ID
	if _, err := svc.Create(CreateRequest{CIDR: "10.0.1.0/24", ParentID: &pid}, "r2"); err != nil {
		t.Fatal(err)
	}
	// Creating 10.0.1.0/24 as a new root overlaps the child.
	if _, err := svc.Create(CreateRequest{CIDR: "10.0.1.0/24"}, "r3"); domain.AsError(err).Code != domain.CodeNetworkOverlap {
		t.Fatalf("expected overlap, got %v", err)
	}
}

func TestAllocateCapacityExceeded(t *testing.T) {
	svc, _ := newTestService(t)
	root, _ := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "r1")
	res, _ := svc.Split(root.ID, SplitRequest{NewPrefix: 28}, "r2")
	child := res.Children[0] // /28 capacity = 14

	if _, err := svc.Allocate(child.ID, AllocateRequest{
		Owner: "team", RequestedCapacity: 100,
	}, "r3"); domain.AsError(err).Code != domain.CodeCapacityExceeded {
		t.Fatalf("expected capacity_exceeded, got %v", err)
	}
	// Within capacity should succeed.
	if _, err := svc.Allocate(child.ID, AllocateRequest{
		Owner: "team", RequestedCapacity: 10,
	}, "r4"); err != nil {
		t.Fatalf("alloc within capacity: %v", err)
	}
}
