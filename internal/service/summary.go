package service

import "subnet-lifecycle/internal/domain"

// Summary computes aggregate allocation statistics across the whole database.
// Utilization is the fraction of networks that are currently occupied
// (allocated or reserved) relative to the total number of registrations.
func (s *Service) Summary() (domain.Summary, error) {
	counts, err := s.store.SummaryCounts()
	if err != nil {
		return domain.Summary{}, err
	}
	byDepth, err := s.store.SummaryByDepth()
	if err != nil {
		return domain.Summary{}, err
	}
	byPrefix, err := s.store.SummaryByPrefix()
	if err != nil {
		return domain.Summary{}, err
	}

	sum := domain.Summary{
		Available: counts[domain.StatusAvailable],
		Reserved:  counts[domain.StatusReserved],
		Allocated: counts[domain.StatusAllocated],
		Split:     counts[domain.StatusSplit],
	}
	sum.Total = sum.Available + sum.Reserved + sum.Allocated + sum.Split
	sum.Occupied = sum.Allocated + sum.Reserved
	sum.Free = sum.Available
	if sum.Total > 0 {
		sum.Utilization = float64(sum.Occupied) / float64(sum.Total)
	}
	sum.ByDepth = byDepth
	sum.ByPrefix = byPrefix
	return sum, nil
}
