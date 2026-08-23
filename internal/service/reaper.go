package service

import (
	"database/sql"
	"log"
	"time"

	"subnet-lifecycle/internal/domain"
)

// ReapExpired finds reserved networks whose expires_at has passed and
// releases them back to available, appending an "expire" change-log entry for
// each. It returns the number of networks reclaimed.
func (s *Service) ReapExpired() (int, error) {
	expired, err := s.store.ExpiredReservedNetworks(s.now())
	if err != nil {
		return 0, err
	}
	reclaimed := 0
	for _, n := range expired {
		if err := s.reapOne(n); err != nil {
			log.Printf("reaper: failed to reclaim %d: %v", n.ID, err)
			continue
		}
		reclaimed++
	}
	return reclaimed, nil
}

func (s *Service) reapOne(n domain.Network) error {
	oldStatus := n.Status
	oldOwner := n.Owner
	return s.tx(func(tx *sql.Tx) error {
		if err := s.store.ReleaseNetwork(tx, n.ID, s.now()); err != nil {
			return err
		}
		cl := changeLog(n.ID, "expire", oldStatus, domain.StatusAvailable, oldOwner, nil,
			map[string]any{"reason": "reservation expired", "before_snapshot": n.Snapshot()}, "reaper")
		return s.store.InsertChange(tx, cl)
	})
}

// Reaper is a background worker that periodically reclaims expired
// reservations until Stop is called.
type Reaper struct {
	svc      *Service
	interval time.Duration
	stop     chan struct{}
	done     chan struct{}
}

// NewReaper builds a Reaper ticking at the given interval.
func NewReaper(svc *Service, interval time.Duration) *Reaper {
	if interval <= 0 {
		interval = time.Minute
	}
	return &Reaper{
		svc:      svc,
		interval: interval,
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
}

// Start launches the tick loop in a goroutine.
func (r *Reaper) Start() {
	go func() {
		defer close(r.done)
		ticker := time.NewTicker(r.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if n, err := r.svc.ReapExpired(); err != nil {
					log.Printf("reaper: %v", err)
				} else if n > 0 {
					log.Printf("reaper: reclaimed %d expired reservation(s)", n)
				}
			case <-r.stop:
				return
			}
		}
	}()
}

// Stop halts the tick loop and waits for it to exit.
func (r *Reaper) Stop() {
	close(r.stop)
	<-r.done
}
