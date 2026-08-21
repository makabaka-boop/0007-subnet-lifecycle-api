package service

import "subnet-lifecycle/internal/domain"

// Summary computes aggregate allocation statistics across the whole database.
// Utilization is the fraction of networks that are currently occupied
// (allocated or reserved) relative to the total number of registrations.
//
// A fresh accumulator is built per call: FillSummaryAccumulator adds the three
// aggregate scans into the accumulator it is given, so reusing a shared
// accumulator across calls would accumulate stale state and double-count rows
// on every subsequent request.
func (s *Service) Summary() (domain.Summary, error) {
	acc := domain.NewSummaryAccumulator()
	if err := s.store.FillSummaryAccumulator(acc); err != nil {
		return domain.Summary{}, err
	}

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
