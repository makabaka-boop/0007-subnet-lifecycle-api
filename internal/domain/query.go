package domain

// Pagination carries limit/offset style paging parameters parsed from query
// string bindings.
type Pagination struct {
	// Page is 1-based. A value <= 0 is treated as 1 by the service.
	Page int `json:"page"`
	// PageSize is the number of rows per page. It is clamped to a
	// configurable maximum by the service.
	PageSize int `json:"page_size"`
}

// PageMeta describes the paging position of a list response.
type PageMeta struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
}

// PageResult wraps a page of items together with its paging metadata.
type PageResult[T any] struct {
	Items []T      `json:"items"`
	Meta  PageMeta `json:"meta"`
}

// NetworkFilter captures the optional query filters of the network list
// endpoint. Zero values mean "no filter".
type NetworkFilter struct {
	CIDR     string // substring match on the canonical cidr text
	Status   Status // exact status match; empty means all
	ParentID *int64 // exact parent match; nil means all
	Owner    string // substring match on owner
}

// ChangeFilter captures the optional query filters of the change-log list
// endpoint. Zero values mean "no filter".
type ChangeFilter struct {
	NetworkID *int64 // exact network match; nil means all
	Action    string // exact action match
	RequestID string // exact request id match
}

// Summary aggregates the current allocation state of all registered networks.
type Summary struct {
	Total       int64          `json:"total"`
	Available   int64          `json:"available"`
	Reserved    int64          `json:"reserved"`
	Allocated   int64          `json:"allocated"`
	Split       int64          `json:"split"`
	Occupied    int64          `json:"occupied"`
	Free        int64          `json:"free"`
	Utilization float64        `json:"utilization"`
	ByDepth     []DepthBucket  `json:"by_depth"`
	ByPrefix    []PrefixBucket `json:"by_prefix"`
}

// SummaryAccumulator collects the rows produced by the summary aggregate
// queries before they are exposed as an API response.
type SummaryAccumulator struct {
	StatusCounts map[Status]int64
	ByDepth      []DepthBucket
	ByPrefix     []PrefixBucket
}

// NewSummaryAccumulator creates an empty accumulator for summary queries.
func NewSummaryAccumulator() *SummaryAccumulator {
	return &SummaryAccumulator{StatusCounts: make(map[Status]int64)}
}

// DepthBucket aggregates counts for a single tree depth.
type DepthBucket struct {
	Depth     int   `json:"depth"`
	Total     int64 `json:"total"`
	Available int64 `json:"available"`
	Reserved  int64 `json:"reserved"`
	Allocated int64 `json:"allocated"`
	Split     int64 `json:"split"`
}

// PrefixBucket aggregates counts for a single prefix length, giving planners
// a view of how many /24s, /28s and so on currently exist in each state.
type PrefixBucket struct {
	PrefixLen int   `json:"prefix_len"`
	Total     int64 `json:"total"`
	Available int64 `json:"available"`
	Reserved  int64 `json:"reserved"`
	Allocated int64 `json:"allocated"`
	Split     int64 `json:"split"`
}
