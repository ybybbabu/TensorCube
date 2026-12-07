package scheduledtask

import (
	"context"
	"log"
	"sync"
	"time"
)

type Scheduler struct {
	service  *Service
	interval time.Duration
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	mu       sync.Mutex
	inFlight map[string]struct{}
}

func NewScheduler(service *Service) *Scheduler {
	return &Scheduler{service: service, interval: 10 * time.Second, inFlight: make(map[string]struct{})}
}

func (s *Scheduler) Start() {
	if s == nil || s.service == nil || s.cancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.tick(ctx)
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.tick(ctx)
			}
		}
	}()
}

func (s *Scheduler) Close() {
	if s == nil || s.cancel == nil {
		return
	}
	s.cancel()
	s.wg.Wait()
	s.cancel = nil
}

func (s *Scheduler) tick(ctx context.Context) {
	tasks, err := s.service.repo.ListDueTasks(ctx, time.Now().UTC(), 20)
	if err != nil {
		log.Printf("scheduled task query failed: %v", err)
		return
	}
	for _, task := range tasks {
		if !s.claim(task.ID) {
			continue
		}
		task := task
		go func() {
			defer s.release(task.ID)
			if err := s.service.execute(ctx, task); err != nil {
				log.Printf("scheduled task %s failed: %v", task.ID, err)
			}
		}()
	}
}

func (s *Scheduler) claim(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.inFlight[id]; exists {
		return false
	}
	s.inFlight[id] = struct{}{}
	return true
}

func (s *Scheduler) release(id string) {
	s.mu.Lock()
	delete(s.inFlight, id)
	s.mu.Unlock()
}
