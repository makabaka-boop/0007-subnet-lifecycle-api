package service

import (
	"os"
	"path/filepath"
	"testing"

	"subnet-lifecycle/internal/domain"
	"subnet-lifecycle/internal/store"
)

func newTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	st, err := store.Open(dbPath, 5000)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close(); os.Remove(dbPath) })
	return New(st, 8, 30), st
}

func TestCreateAndTree(t *testing.T) {
	svc, _ := newTestService(t)
	root, err := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "r1")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if root.Status != domain.StatusAvailable {
		t.Errorf("status = %s", root.Status)
	}
	node, err := svc.Tree(root.ID)
	if err != nil {
		t.Fatalf("tree: %v", err)
	}
	if node.Network.CIDR != "10.0.0.0/24" {
		t.Errorf("tree root = %s", node.Network.CIDR)
	}
}

func TestSplitAllocateReleaseReuse(t *testing.T) {
	svc, _ := newTestService(t)
	root, _ := svc.Create(CreateRequest{CIDR: "10.0.0.0/24"}, "r1")

	res, err := svc.Split(root.ID, SplitRequest{NewPrefix: 28}, "r2")
	if err != nil {
		t.Fatalf("split: %v", err)
	}
	if len(res.Children) != 16 {
		t.Fatalf("children = %d, want 16", len(res.Children))
	}
	if res.Parent.Status != domain.StatusSplit {
		t.Errorf("parent status = %s, want split", res.Parent.Status)
	}

	child := res.Children[0]
	alloc, err := svc.Allocate(child.ID, AllocateRequest{Owner: "team-a"}, "r3")
	if err != nil {
		t.Fatalf("allocate: %v", err)
	}
	if alloc.Status != domain.StatusAllocated {
		t.Errorf("status = %s", alloc.Status)
	}

	// Duplicate allocate should fail.
	if _, err := svc.Allocate(child.ID, AllocateRequest{Owner: "team-b"}, "r4"); err == nil {
		t.Fatal("expected duplicate allocate to fail")
	}

	if _, err := svc.Release(child.ID, "r5"); err != nil {
		t.Fatalf("release: %v", err)
	}
	// Reuse after release.
	if _, err := svc.Allocate(child.ID, AllocateRequest{Owner: "team-c"}, "r6"); err != nil {
		t.Fatalf("reallocate after release: %v", err)
	}
}

func TestOverlapSiblingRejected(t *testing.T) {
	svc, _ := newTestService(t)
	if _, err := svc.Create(CreateRequest{CIDR: "10.0.0.0/25"}, "r1"); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Create(CreateRequest{CIDR: "10.0.0.64/26"}, "r2")
	de := domain.AsError(err)
	if de == nil || de.Code != domain.CodeNetworkOverlap {
		t.Fatalf("expected overlap, got %v", err)
	}
}

func TestParentContainmentRejected(t *testing.T) {
	svc, _ := newTestService(t)
	parent, _ := svc.Create(CreateRequest{CIDR: "10.0.0.0/25"}, "r1")
	pid := parent.ID
	_, err := svc.Create(CreateRequest{CIDR: "10.0.0.128/26", ParentID: &pid}, "r2")
	de := domain.AsError(err)
	if de == nil || de.Code != domain.CodeNotContained {
		t.Fatalf("expected not_contained, got %v", err)
	}
}

func TestPrefixOutOfRange(t *testing.T) {
	svc, _ := newTestService(t)
	_, err := svc.Create(CreateRequest{CIDR: "10.0.0.0/7"}, "r1")
	de := domain.AsError(err)
	if de == nil || de.Code != domain.CodePrefixOutOfRange {
		t.Fatalf("expected prefix_out_of_range, got %v", err)
	}
}
