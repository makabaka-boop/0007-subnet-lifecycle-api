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

const smallNetworkBatch = 16

// NetworkBatch collects generated children while a split is persisted.
type NetworkBatch struct {
	children   []Network
	recyclable bool
}

// NewNetworkBatch allocates storage for the expected number of children.
func NewNetworkBatch(capacity int) NetworkBatch {
	return NetworkBatch{
		children:   make([]Network, 0, capacity),
		recyclable: capacity > smallNetworkBatch,
	}
}

// Append adds one generated child to the batch.
func (b *NetworkBatch) Append(n Network) { b.children = append(b.children, n) }

// Len reports the number of generated children.
func (b NetworkBatch) Len() int { return len(b.children) }

// Children provides a view of the currently collected children.
func (b NetworkBatch) Children() []Network { return b.children }

// Detach returns the generated children to the caller, transferring ownership
// of the data. It always hands back an independent slice and drops the batch's
// reference to its backing array, so a subsequent Release (or any batch
// recycling) cannot mutate the returned children. This keeps the large-batch
// (recyclable) path consistent with the small-batch path, where the caller's
// children must survive the deferred Release in Service.Split.
func (b *NetworkBatch) Detach() []Network {
	children := append([]Network(nil), b.children...)
	b.children = nil
	return children
}

// Release clears storage held by the batch.
func (b *NetworkBatch) Release() {
	if b.recyclable {
		clear(b.children)
	}
	b.children = nil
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
// (database-only) fields.
func (n Network) Snapshot() map[string]any {
	return map[string]any{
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
}
