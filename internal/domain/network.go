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

	// cachedSnapshot holds the lazily built snapshot map for this value. It is
	// populated on the first Snapshot call and then reused verbatim, so the
	// pointers captured inside remain aliases of this Network's pointer fields.
	cachedSnapshot map[string]any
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
// (database-only) fields. The map is built once and cached on the receiver so
// repeated calls return the exact same map instance whose scalar pointers
// (name, description, purpose, owner, expires_at) stay bound to whatever the
// receiver's pointer fields referenced at the time of the first call.
func (n *Network) Snapshot() map[string]any {
	if n.cachedSnapshot != nil {
		return n.cachedSnapshot
	}
	n.cachedSnapshot = map[string]any{
		"id":             n.ID,
		"cidr":           n.CIDR,
		"prefix_len":     n.PrefixLen,
		"network_addr":   n.NetworkAddr,
		"broadcast_addr": n.BroadcastAddr,
		"capacity":       n.Capacity,
		"parent_id":      n.ParentID,
		"status":         string(n.Status),
		"name":           n.Name,
		"description":    n.Description,
		"purpose":        n.Purpose,
		"owner":          n.Owner,
		"depth":          n.Depth,
		"expires_at":     n.ExpiresAt,
	}
	return n.cachedSnapshot
}
