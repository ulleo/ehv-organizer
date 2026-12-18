package library

import (
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

// Only counts, fixed labels and durations may enter the batch log.
type packMetrics struct {
	Scope        string         `json:"scope"`
	Total        int            `json:"total"`
	Success      int            `json:"success"`
	Skipped      int            `json:"skipped"`
	Failed       int            `json:"failed"`
	ElapsedMS    float64        `json:"elapsed_ms"`
	WriteMS      float64        `json:"write_ms"`
	SyncMS       float64        `json:"sync_ms"`
	PublishMS    float64        `json:"publish_ms"`
	WaitMS       float64        `json:"wait_ms"`
	Prefetched   int            `json:"prefetched"`
	Pages        int            `json:"pages"`
	Bytes        int64          `json:"bytes"`
	SlowestIndex int            `json:"slowest_index,omitempty"`
	SlowestMS    float64        `json:"slowest_ms,omitempty"`
	Failures     map[string]int `json:"failures,omitempty"`
}

type packStats struct {
	packMetrics
	write, sync, publish, wait, slowest time.Duration
}

// Only the owner reads job timings, after receiving done. Count discarded
// speculative work too, but only successful outputs contribute pages and bytes.
func (s *packStats) addWork(index int, j *packJob) {
	s.write += j.writeTime
	s.sync += j.syncTime
	s.publish += j.publishTime
	s.wait += j.waitTime
	// Waiting for a worker overlaps its write and sync.
	if work := j.writeTime + j.syncTime + j.publishTime; work > s.slowest {
		s.slowest = work
		s.SlowestIndex = index
	}
}

func (s *packStats) failure(stage string) {
	if s.Failures == nil {
		s.Failures = make(map[string]int)
	}
	s.Failures[stage]++
}

func (s *packStats) summary(r tasks.Result, err error, elapsed time.Duration) packMetrics {
	if err != nil {
		s.failure("setup")
	}
	s.Total, s.Success, s.Skipped, s.Failed = r.Total, r.Success, r.Skipped, r.Failed
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	s.ElapsedMS, s.WriteMS, s.SyncMS = ms(elapsed), ms(s.write), ms(s.sync)
	s.PublishMS, s.WaitMS, s.SlowestMS = ms(s.publish), ms(s.wait), ms(s.slowest)
	return s.packMetrics
}
