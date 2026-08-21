package service

import (
	"database/sql"

	"subnet-lifecycle/internal/domain"
	"subnet-lifecycle/internal/ipam"
)

// Split divides an available network into all subnets of NewPrefix length,
// marking the parent as a container (split) inside a single transaction.
func (s *Service) Split(id int64, req SplitRequest, requestID string) (SplitResult, error) {
	parent, err := s.store.GetNetworkByID(id)
	if err != nil {
		return SplitResult{}, domain.NewError(domain.CodeNetworkNotFound, "network not found")
	}
	if parent.Status != domain.StatusAvailable {
		return SplitResult{}, domain.NewError(domain.CodeInvalidState,
			"only available networks can be split")
	}
	if req.NewPrefix <= parent.PrefixLen {
		return SplitResult{}, domain.NewError(domain.CodeInvalidPrefix,
			"new_prefix must be greater than current prefix_len")
	}
	if req.NewPrefix > s.maxPrefix {
		return SplitResult{}, domain.NewError(domain.CodePrefixOutOfRange,
			"new_prefix exceeds configured max")
	}

	pref, err := ipam.PrefixOf(parent.CIDR)
	if err != nil {
		return SplitResult{}, err
	}
	subnets, err := ipam.NewSubnetSet(pref, req.NewPrefix)
	if err != nil {
		return SplitResult{}, err
	}
	defer subnets.Release()

	batch := domain.NewNetworkBatch(subnets.Len())
	defer batch.Release()
	err = s.tx(func(tx *sql.Tx) error {
		if err := s.store.UpdateNetworkStatus(tx, parent.ID, domain.StatusSplit, nil, nil, s.now()); err != nil {
			return err
		}
		for i := 0; i < subnets.Len(); i++ {
			sub := subnets.At(i)
			prefixLen, netAddr, bcast, capacity, err := ipam.Parse(sub.String())
			if err != nil {
				return err
			}
			child := domain.Network{
				CIDR:          sub.String(),
				PrefixLen:     prefixLen,
				NetworkAddr:   netAddr,
				BroadcastAddr: bcast,
				Capacity:      capacity,
				ParentID:      &parent.ID,
				Status:        domain.StatusAvailable,
				Depth:         parent.Depth + 1,
				CreatedAt:     s.now(),
				UpdatedAt:     s.now(),
			}
			childID, err := s.store.InsertNetwork(tx, child)
			if err != nil {
				return err
			}
			child.ID = childID
			batch.Append(child)
			cl := changeLog(childID, "split", "", domain.StatusAvailable, nil, nil,
				child.Snapshot(), requestID)
			if err := s.store.InsertChange(tx, cl); err != nil {
				return err
			}
		}
		cl := changeLog(parent.ID, "split", domain.StatusAvailable, domain.StatusSplit, nil, nil,
			map[string]any{"new_prefix": req.NewPrefix, "children": batch.Len(), "snapshot": parent.Snapshot()}, requestID)
		return s.store.InsertChange(tx, cl)
	})
	if err != nil {
		return SplitResult{}, err
	}
	parent.Status = domain.StatusSplit
	return SplitResult{Parent: parent, Children: batch.Detach()}, nil
}
