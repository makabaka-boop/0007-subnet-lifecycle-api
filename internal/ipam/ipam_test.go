package ipam

import (
	"testing"

	"subnet-lifecycle/internal/domain"
)

func TestParseValidCanonical(t *testing.T) {
	prefix, netAddr, bcast, capacity, err := Parse("10.0.0.0/24")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if prefix != 24 {
		t.Errorf("prefix = %d, want 24", prefix)
	}
	if netAddr != "10.0.0.0" {
		t.Errorf("network = %q", netAddr)
	}
	if bcast != "10.0.0.255" {
		t.Errorf("broadcast = %q", bcast)
	}
	if capacity != 254 {
		t.Errorf("capacity = %d, want 254", capacity)
	}
}

func TestParseHostBitsNonZero(t *testing.T) {
	_, _, _, _, err := Parse("10.0.0.1/24")
	de := domain.AsError(err)
	if de == nil || de.Code != domain.CodeInvalidCIDR {
		t.Fatalf("expected invalid_cidr, got %v", err)
	}
}

func TestParseInvalidCIDR(t *testing.T) {
	if _, _, _, _, err := Parse("999.0.0.0/8"); err == nil {
		t.Fatal("expected error")
	}
	if _, _, _, _, err := Parse("not-a-cidr"); err == nil {
		t.Fatal("expected error")
	}
}

func TestParseBoundaryPrefixes(t *testing.T) {
	if _, _, _, _, err := Parse("10.0.0.0/8"); err != nil {
		t.Errorf("/8 should parse: %v", err)
	}
	if _, _, _, _, err := Parse("192.168.1.0/30"); err != nil {
		t.Errorf("/30 should parse: %v", err)
	}
	if _, _, _, capacity, err := Parse("192.168.1.0/30"); err != nil || capacity != 2 {
		t.Errorf("/30 capacity = %d err=%v, want 2", capacity, err)
	}
}

func TestSubnetsExactCover(t *testing.T) {
	parent, err := PrefixOf("10.0.0.0/24")
	if err != nil {
		t.Fatal(err)
	}
	subs, err := Subnets(parent, 26)
	if err != nil {
		t.Fatal(err)
	}
	if len(subs) != 4 {
		t.Fatalf("got %d subnets, want 4", len(subs))
	}
	want := []string{"10.0.0.0/26", "10.0.0.64/26", "10.0.0.128/26", "10.0.0.192/26"}
	for i, s := range subs {
		if s.String() != want[i] {
			t.Errorf("subnet[%d] = %s, want %s", i, s.String(), want[i])
		}
	}
}

func TestSubnetsPrefixNotGreater(t *testing.T) {
	parent, _ := PrefixOf("10.0.0.0/24")
	if _, err := Subnets(parent, 24); err == nil {
		t.Fatal("expected error for equal prefix")
	}
	if _, err := Subnets(parent, 20); err == nil {
		t.Fatal("expected error for smaller prefix")
	}
}

func TestOverlaps(t *testing.T) {
	a, _ := PrefixOf("10.0.0.0/25")
	b, _ := PrefixOf("10.0.0.128/25")
	c, _ := PrefixOf("10.0.0.64/26")
	if Overlaps(a, b) {
		t.Error("10.0.0.0/25 and 10.0.0.128/25 should not overlap")
	}
	if !Overlaps(a, c) {
		t.Error("10.0.0.0/25 and 10.0.0.64/26 should overlap")
	}
}
