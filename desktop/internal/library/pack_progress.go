package library

import (
	"io"
	"math"
	"sync"
	"time"

	"github.com/ulleo/ehv-organizer/desktop/internal/tasks"
)

// Only the batch owner advances committed counts. Workers report bytes accepted
// by the temporary files and completion of the write and sync stages.
type packTracker struct {
	mu         sync.Mutex
	update     func(tasks.PackProgress)
	state      tasks.PackProgress
	start      time.Time
	sample     time.Time
	sampleSize int64
	total      int
	base       int
	written    float64
}

const (
	writeShare = 0.90
	syncShare  = 0.05
)

func (t *packTracker) push(work float64) {
	now := time.Now()
	p := &t.state
	p.ElapsedMS = now.Sub(t.start).Milliseconds()
	// Smooth the short bursts from the 4 MiB buffers across several seconds.
	if dt := now.Sub(t.sample).Seconds(); dt >= 1 {
		rate := float64(p.Bytes-t.sampleSize) / dt
		if t.sampleSize == 0 {
			p.Rate = rate
		} else {
			p.Rate += (rate - p.Rate) * (1 - math.Exp(-dt/3))
		}
		t.sample, t.sampleSize = now, p.Bytes
	}
	// Replanning can discard staged output. Never move backward or signal
	// completion while publication and database commits are still pending.
	p.Fraction = max(p.Fraction, min(0.999, work/float64(t.total)))
	t.update(*p)
}

func (t *packTracker) begin(index int, group []*packJob) {
	t.base, t.written = index, 0
	t.state.Stage, t.state.GroupSize, t.state.GroupDone = "writing", len(group), 0
	for _, job := range group {
		job.meter = &archiveMeter{Writer: job.file, tracker: t}
	}
	t.push(float64(index))
}

// A book contributes up to 90% while writing, 5% after sync and the rest
// after publication. This is a progress estimate, not a count of saved books.
func (t *packTracker) advance(bytes int, delta float64, done bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state.Bytes += int64(bytes)
	t.written += delta
	if done {
		t.state.GroupDone++
		if t.state.GroupDone == t.state.GroupSize {
			t.state.Stage, t.state.GroupDone = "syncing", 0
		}
	}
	t.push(float64(t.base) + writeShare*t.written)
}

func (t *packTracker) synced() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state.GroupDone++
	t.push(float64(t.base) + writeShare*t.written + syncShare*float64(t.state.GroupDone))
}

// Replanning may have replaced only the first of several pending archives.
func (t *packTracker) publish(index, pending int) {
	t.base = index
	t.state.Stage, t.state.GroupSize, t.state.GroupDone = "publishing", pending, 0
	t.push(float64(index) + (writeShare+syncShare)*float64(pending))
}

func (t *packTracker) processed(r tasks.Result) {
	p := &t.state
	p.Success, p.Skipped, p.Failed = r.Success, r.Skipped, r.Failed
	done := p.Success + p.Skipped + p.Failed
	if p.Stage == "publishing" {
		p.GroupDone = done - t.base
		if p.GroupDone < p.GroupSize {
			t.push(float64(done) + (writeShare+syncShare)*float64(p.GroupSize-p.GroupDone))
			return
		}
	}
	p.Stage, p.GroupSize, p.GroupDone = "checking", 0, 0
	t.push(float64(done))
}

// Count after the reusable buffer, not on each zip.Write. Estimate each
// book's size from the directory entries already selected by the packer.
type archiveMeter struct {
	io.Writer
	tracker *packTracker
	size    int64
	written int64
	share   float64
}

func (m *archiveMeter) Write(data []byte) (int, error) {
	n, err := m.Writer.Write(data)
	m.written += int64(n)
	var share float64
	if m.size > 0 {
		share = min(1, float64(m.written)/float64(m.size))
	}
	m.tracker.advance(n, share-m.share, false)
	m.share = share
	return n, err
}
