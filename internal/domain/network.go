package domain

import "time"

// Status is the lifecycle state of a network segment.
type Status string

const (
	StatusAvailable Status = "available"
	StatusReserved  Status = "reserved"
	StatusAllocated Status = "allocated"
	StatusSplit     Status = "split"
)

// ValidStatus reports whether s is a known status.
func ValidStatus(s Status) bool {
	switch s {
	case StatusAvailable, StatusReserved, StatusAllocated, StatusSplit:
		return true
	}
	return false
}

// Network is the persisted representation of a CIDR segment.
type Network struct {
	ID            int64      `json:"id"`
	CIDR          string     `json:"cidr"`
	PrefixLen     int        `json:"prefix_len"`
	NetworkAddr   string     `json:"network_addr"`
	BroadcastAddr string     `json:"broadcast_addr"`
	Capacity      int64      `json:"capacity"`
	ParentID      *int64     `json:"parent_id,omitempty"`
	Status        Status     `json:"status"`
	Name          *string    `json:"name,omitempty"`
	Description   *string    `json:"description,omitempty"`
	Purpose       *string    `json:"purpose,omitempty"`
	Owner         *string    `json:"owner,omitempty"`
	Depth         int        `json:"depth"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// ChangeLog records one auditable mutation of a network.
type ChangeLog struct {
	ID           int64     `json:"id"`
	NetworkID    int64     `json:"network_id"`
	Action       string    `json:"action"`
	BeforeStatus Status    `json:"before_status"`
	AfterStatus  Status    `json:"after_status"`
	OwnerBefore  *string   `json:"owner_before,omitempty"`
	OwnerAfter   *string   `json:"owner_after,omitempty"`
	Detail       string    `json:"detail"`
	RequestID    string    `json:"request_id"`
	CreatedAt    time.Time `json:"created_at"`
}

// Node is a network plus its children, used for the tree endpoint.
type Node struct {
	Network  Network `json:"network"`
	Children []Node  `json:"children"`
}

// Snapshot returns a JSON-friendly map of the key auditable fields of a
// network, used to populate change_log details without leaking internal
// (database-only) fields. It builds a fresh map on every call so the scalar
// pointers (name, description, purpose, owner, expires_at) always reflect the
// receiver's current field values at call time, never a stale snapshot frozen
// at an earlier mutation. Each scalar pointer is dereferenced into its plain
// value (and a nil pointer into an untyped nil), so a nil field round-trips as
// a nil map entry rather than a typed nil pointer hiding inside an interface.
func (n *Network) Snapshot() map[string]any {
	return map[string]any{
		"id":             n.ID,
		"cidr":           n.CIDR,
		"prefix_len":     n.PrefixLen,
		"network_addr":   n.NetworkAddr,
		"broadcast_addr": n.BroadcastAddr,
		"capacity":       n.Capacity,
		"parent_id":      derefInt64(n.ParentID),
		"status":         string(n.Status),
		"name":           derefStr(n.Name),
		"description":    derefStr(n.Description),
		"purpose":        derefStr(n.Purpose),
		"owner":          derefStr(n.Owner),
		"depth":          n.Depth,
		"expires_at":     derefTime(n.ExpiresAt),
	}
}

// derefStr returns the string a *string points at, or an untyped nil when the
// pointer is nil so callers comparing against nil see nil rather than a typed
// nil pointer wrapped in an interface.
func derefStr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func derefInt64(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func derefTime(p *time.Time) any {
	if p == nil {
		return nil
	}
	// Mirror store.NormalizeDetail's *time.Time handling so the snapshot's
	// expires_at serializes identically whether read directly or persisted
	// through the change-log detail normalizer.
	return p.UTC().Format(time.RFC3339)
}
