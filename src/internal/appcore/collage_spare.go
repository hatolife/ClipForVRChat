package appcore

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// A fast second pass has at most three new views. If one first-pass
// view still needs a correction, render its trial on an idle camera in
// the same import. The prepared paths and editor assignments stay intact.
type dollySpare struct {
	layout   collage.Layout
	fallback sampleDolly
	first    *dollyReshoot
	indices  []int
	path     string
	previous int
	route    dollyRoute
	samples  dollySamples
	err      error
}

func (s *dollySpare) pending() bool { return s != nil && s.path != "" }

func (s *dollySpare) close() {
	if s.pending() {
		os.Remove(s.path)
		s.path = ""
	}
}

func (s *dollySpare) prepare(r *dollyReshoot, views []CameraViewConfig, indices []int) bool {
	p := r.shot.Plan
	id := p.ids[indices[0]]
	// Camera 1 can render different focus and brightness from the other
	// cameras even with identical optics. Never move its image to a spare.
	// Keep the separate vertical trial for black crops as well.
	if p.slots[indices[0]] == 0 || r.black[id] {
		return false
	}
	for _, i := range indices {
		if p.ids[i] != id || r.images[i] == nil {
			return false
		}
	}
	route := slices.Clone(p.Second)
	slot := slices.Index(route, id)
	if slot < 0 {
		slot = len(route) - 1
		if slices.Contains(p.slots, 4+slot) {
			return false // Never overwrite a required second-pass view.
		}
		route[slot] = id
	}
	trial, err := WriteCollageDolly(filepath.Dir(r.shot.FirstPath), views, route)
	if err != nil {
		return false
	}
	s.route = dollyRoute{views, route}
	s.first, s.indices, s.path = r, indices, trial.Path
	s.previous = slices.Index(p.slots, slot)
	return true
}

// Use the idle receiver from pass one. Always join both reads, even on
// cancellation, before closing pipes, changing paths or deciding to retry.
func (s *dollySpare) readSecond(first, second passInput, after int64) ([]image.Image, int64, int64, error) {
	if !s.pending() {
		return second.readFrames()
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		name := s.layout.Panels[s.previous].Sender
		s.samples, s.err = readWarmDolly(first, []string{name}, []int{s.previous}, after, s.first.log, s.fallback)
	})
	defer wg.Wait()
	return second.readFrames()
}

func (s *dollySpare) accept() bool {
	r := s.first
	ok := s.err == nil
	if ok {
		for _, frame := range []image.Image{s.samples.first[0], s.samples.second[0]} {
			if frame == nil || sameDollyFrame(r.images[s.previous], frame) || sameDollyFrame(r.images[s.indices[0]], frame) {
				ok = false
				break
			}
			for _, i := range s.indices {
				ok = ok && clearPanel(r.plan.PanelLight(i, frame))
			}
		}
	}
	AppendDiagnosticLog(r.log, "collage dark: parallel panel=%d sender=%d clear=%t error=%v", s.indices[0]+1, r.shot.Plan.slots[s.previous]+1, ok, s.err)
	if ok {
		for _, i := range s.indices {
			r.images[i] = s.samples.second[0]
		}
		r.shot.adjusted = append(r.shot.adjusted, s.indices...)
		r.shot.rememberRoute(s.route, s.indices)
	}
	return ok
}

// Neither half of a suspect combined read is committed. Retry the first
// correction separately with a clean receiver and conservative timings.
// The caller then reloads the original second path on fresh receivers.
func (s *dollySpare) separate(after int64) int64 {
	r := s.first
	s.close()
	r.end = max(after, s.samples.end)
	r.spare, r.read = nil, s.fallback
	r.tryPosition(s.indices, false)
	return r.end
}
