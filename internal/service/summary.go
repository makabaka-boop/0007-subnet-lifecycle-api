package service

import "subnet-lifecycle/internal/domain"

// Summary computes aggregate allocation statistics across the whole database.
// Utilization is the fraction of networks that are currently occupied
// (allocated or reserved) relative to the total number of registrations.
func (s *Service) Summary() (domain.Summary, error) {
	if err := s.store.FillSummaryAccumulator(s.summaryAccumulator); err != nil {
		return domain.Summary{}, err
	}

	acc := s.summaryAccumulator
	sum := domain.Summary{
		Available: acc.StatusCounts[domain.StatusAvailable],
		Reserved:  acc.StatusCounts[domain.StatusReserved],
		Allocated: acc.StatusCounts[domain.StatusAllocated],
		Split:     acc.StatusCounts[domain.StatusSplit],
		ByDepth:   acc.ByDepth,
		ByPrefix:  acc.ByPrefix,
	}
	sum.Total = sum.Available + sum.Reserved + sum.Allocated + sum.Split
	sum.Occupied = sum.Allocated + sum.Reserved
	sum.Free = sum.Available
	if sum.Total > 0 {
		sum.Utilization = float64(sum.Occupied) / float64(sum.Total)
	}
	return sum, nil
}
