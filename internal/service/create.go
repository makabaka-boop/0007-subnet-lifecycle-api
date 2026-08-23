package service

import (
	"database/sql"
	"net/netip"

	"subnet-lifecycle/internal/domain"
	"subnet-lifecycle/internal/ipam"
)

// Create registers a new network segment, validating CIDR, prefix range,
// parent containment and sibling overlap before persisting inside a transaction.
func (s *Service) Create(req CreateRequest, requestID string) (domain.Network, error) {
	if req.CIDR == "" {
		return domain.Network{}, domain.NewError(domain.CodeInvalidCIDR, "cidr is required")
	}
	cidr, err := ipam.Normalize(req.CIDR)
	if err != nil {
		return domain.Network{}, err
	}
	pref, err := ipam.PrefixOf(cidr)
	if err != nil {
		return domain.Network{}, err
	}
	if pref.Bits() < s.minPrefix || pref.Bits() > s.maxPrefix {
		return domain.Network{}, domain.NewError(domain.CodePrefixOutOfRange,
			"prefix must be within ["+s.itoa(s.minPrefix)+"-"+s.itoa(s.maxPrefix)+"]")
	}
	prefixLen, netAddr, bcast, capacity, err := ipam.Parse(cidr)
	if err != nil {
		return domain.Network{}, err
	}

	var parent *domain.Network
	if req.ParentID != nil {
		p, err := s.store.GetNetworkByID(*req.ParentID)
		if err != nil {
			return domain.Network{}, domain.NewError(domain.CodeInvalidParent, "parent not found")
		}
		parentPref, err := ipam.PrefixOf(p.CIDR)
		if err != nil {
			return domain.Network{}, err
		}
		if !containsPrefix(parentPref, pref) {
			return domain.Network{}, domain.NewError(domain.CodeNotContained, "cidr must be contained within parent")
		}
		parent = &p
	}

	depth := 0
	if parent != nil {
		depth = parent.Depth + 1
	}

	n := domain.Network{
		CIDR:          cidr,
		PrefixLen:     prefixLen,
		NetworkAddr:   netAddr,
		BroadcastAddr: bcast,
		Capacity:      capacity,
		ParentID:      req.ParentID,
		Status:        domain.StatusAvailable,
		Name:          req.Name,
		Description:   req.Description,
		Depth:         depth,
		CreatedAt:     s.now(),
		UpdatedAt:     s.now(),
	}

	if err := s.checkTopologyOverlap(pref, req.ParentID); err != nil {
		return domain.Network{}, err
	}

	if req.DryRun {
		return n, nil
	}

	err = s.tx(func(tx *sql.Tx) error {
		id, err := s.store.InsertNetwork(tx, n)
		if err != nil {
			return err
		}
		n.ID = id
		cl := changeLog(id, "create", "", domain.StatusAvailable, nil, nil, n.Snapshot(), requestID)
		return s.store.InsertChange(tx, cl)
	})
	if err != nil {
		return domain.Network{}, err
	}
	return n, nil
}

// checkTopologyOverlap enforces the global non-overlap invariant: the new
// prefix must not overlap any existing network except its own ancestors.
// Ancestors legitimately contain the new prefix, so they are exempted.
func (s *Service) checkTopologyOverlap(pref netip.Prefix, parentID *int64) error {
	all, err := s.store.AllNetworks()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		return nil
	}

	// Build the set of allowed ancestor ids (the parent and its parents).
	allowed := make(map[int64]bool)
	if parentID != nil {
		allowed[*parentID] = true
		anc, err := s.store.Ancestors(*parentID)
		if err != nil {
			return err
		}
		for _, id := range anc {
			allowed[id] = true
		}
	}

	for _, existing := range all {
		if allowed[existing.ID] {
			continue
		}
		ep, err := ipam.PrefixOf(existing.CIDR)
		if err != nil {
			return err
		}
		if ipam.Overlaps(ep, pref) {
			return domain.NewError(domain.CodeNetworkOverlap,
				"cidr overlaps existing network "+existing.CIDR)
		}
	}
	return nil
}

func containsPrefix(outer, inner netip.Prefix) bool {
	return outer.Bits() <= inner.Bits() && outer.Contains(inner.Addr())
}

func (s *Service) itoa(n int) string {
	return iToa(n)
}

func iToa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
