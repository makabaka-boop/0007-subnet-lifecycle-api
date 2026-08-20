package domain

import (
	"testing"
	"time"
)

func TestValidStatus(t *testing.T) {
	for _, s := range []Status{StatusAvailable, StatusReserved, StatusAllocated, StatusSplit} {
		if !ValidStatus(s) {
			t.Errorf("expected %q to be valid", s)
		}
	}
	if ValidStatus("bogus") {
		t.Error("bogus should not be valid")
	}
}

func TestHTTPStatusMapping(t *testing.T) {
	cases := map[ErrorCode]int{
		CodeInvalidJSON:      400,
		CodeNetworkNotFound:  404,
		CodeNetworkOverlap:   409,
		CodeCapacityExceeded: 409,
		CodeInternal:         500,
	}
	for code, want := range cases {
		if got := HTTPStatus(code); got != want {
			t.Errorf("HTTPStatus(%s) = %d, want %d", code, got, want)
		}
	}
}

func TestSnapshot(t *testing.T) {
	exp := time.Now().UTC()
	n := Network{
		ID:        7,
		CIDR:      "10.0.0.0/24",
		PrefixLen: 24,
		Status:    StatusAvailable,
		ExpiresAt: &exp,
	}
	snap := n.Snapshot()
	if snap["id"].(int64) != 7 || snap["cidr"] != "10.0.0.0/24" {
		t.Fatalf("snapshot = %v", snap)
	}
	if snap["status"] != "available" {
		t.Fatalf("snapshot status = %v", snap["status"])
	}
}

func TestNetworkNotFoundError(t *testing.T) {
	err := NewError(CodeNetworkNotFound, "missing")
	if err.Error() != "network_not_found: missing" {
		t.Fatalf("error string = %q", err.Error())
	}
}
