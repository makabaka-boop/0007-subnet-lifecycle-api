package service

import (
	"subnet-lifecycle/internal/domain"
)

// Tree returns the subtree rooted at the given network id.
func (s *Service) Tree(id int64) (domain.Node, error) {
	root, err := s.store.GetNetworkByID(id)
	if err != nil {
		return domain.Node{}, domain.NewError(domain.CodeNetworkNotFound, "network not found")
	}
	all, err := s.store.AllNetworks()
	if err != nil {
		return domain.Node{}, err
	}
	byParent := make(map[int64][]domain.Network)
	for _, n := range all {
		if n.ParentID != nil {
			byParent[*n.ParentID] = append(byParent[*n.ParentID], n)
		}
	}
	return buildNode(root, byParent), nil
}

func buildNode(n domain.Network, byParent map[int64][]domain.Network) domain.Node {
	node := domain.Node{Network: n, Children: []domain.Node{}}
	for _, c := range byParent[n.ID] {
		node.Children = append(node.Children, buildNode(c, byParent))
	}
	return node
}
