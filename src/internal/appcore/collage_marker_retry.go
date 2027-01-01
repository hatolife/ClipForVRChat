package appcore

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// Keep the same sender, pose and optics. Sender 1 and additional senders
// can render different views even with the same requested rotation.
// Only the other lenses move, on an app-owned throwaway route.
func (r dollyRoute) isolate(id string, level bool) ([]CameraViewConfig, int) {
	target, ok := r.view(id)
	if !ok {
		return nil, -1
	}
	var active []string
	for _, name := range r.ids {
		if !slices.Contains(active, name) {
			active = append(active, name)
		}
	}
	views := slices.Clone(r.views)
	for i := range views {
		v := &views[i]
		if v.ID == id && level {
			v.Pose.Rotation.X, v.Pose.Rotation.Z = 0, 0
		}
		if v.ID == id || !slices.Contains(active, v.ID) {
			continue
		}
		v.CoordinateSpace = target.CoordinateSpace
		v.Pose.Position = target.Pose.Position
		// A downward-facing lens can see directly below its own
		// position. Keep the other cameras on the opposite side.
		if !level && math.Sin(target.Pose.Rotation.X*math.Pi/180) > 0 {
			v.Pose.Position.Y += 8
		} else {
			v.Pose.Position.Y -= 8
		}
	}
	return views, slices.Index(active, id)
}

type markerExposure struct {
	panels    []int
	lenses    []dollyLens
	route     dollyRoute
	innerBand bool
	zoom      float64
}

// A repeated source must stay identical across panels. A retained
// blackout means the original must be preserved for all of them.
func (s *DollyShot) markerPanels(id string) []int {
	var panels []int
	for k, name := range s.Plan.ids {
		if name != id {
			continue
		}
		if slices.Contains(s.retained, k) {
			return nil
		}
		panels = append(panels, k)
	}
	return panels
}

func (s *DollyShot) markerExposures(plan *collage.Plan, images []image.Image) []markerExposure {
	if s.Plan == nil || len(images) != len(s.Plan.ids) {
		return nil
	}
	var jobs []markerExposure
	for i, id := range s.Plan.ids {
		if slices.Index(s.Plan.ids, id) != i {
			continue
		}
		src, ok := images[i].(*image.RGBA)
		if !ok || src == nil {
			continue
		}
		job := markerExposure{route: s.markerRoute(i)}
		job.zoom = s.viewZoom(id)
		band := innerDollyStripe(src, job.zoom)
		lenses := job.route.markers(src, id, job.zoom, band)
		if len(lenses) == 0 {
			continue
		}
		job.panels = s.markerPanels(id)
		for _, k := range job.panels {
			for _, d := range lenses {
				if !slices.Contains(job.lenses, d) && plan.UsesSource(k, src.Rect, d.area().Add(src.Rect.Min)) {
					job.lenses = append(job.lenses, d)
					if !band.Empty() && d.area().Overlaps(band) {
						job.innerBand = true
					}
				}
			}
		}
		if len(job.panels) > 0 && len(job.lenses) > 0 {
			// A turn can shift a near-camera band between the lenses or
			// outside them. Require the optical profile of the outer edges
			// when the visible cameras are all on the same side.
			if !job.innerBand && !band.Empty() && slices.ContainsFunc(job.panels, func(k int) bool {
				return plan.UsesSource(k, src.Rect, band.Add(src.Rect.Min))
			}) {
				between := slices.ContainsFunc(job.lenses, func(d dollyLens) bool { return d.x < band.Min.X }) &&
					slices.ContainsFunc(job.lenses, func(d dollyLens) bool { return d.x >= band.Max.X })
				job.innerBand = between || matchesDollyEdge(src, job.zoom, band)
			}
			jobs = append(jobs, job)
		}
	}
	return jobs
}

// Both reads must be newer, stable, clear of the marker and close to the
// original framing. A stopped path can still return a fresh Spout frame
// showing the handheld camera or a Dolly point menu.
func (job markerExposure) clean(plan *collage.Plan, original []image.Image, samples dollySamples) *image.RGBA {
	if len(samples.first) != 1 || len(samples.second) != 1 {
		return nil
	}
	a, ok := samples.first[0].(*image.RGBA)
	b, ok2 := samples.second[0].(*image.RGBA)
	if !ok || !ok2 || a == nil || b == nil || !dollyFrameWithin(a, b, 20, 8) {
		return nil
	}
	base := original[job.panels[0]]
	for _, frame := range []*image.RGBA{a, b} {
		if !dollyFrameWithin(base, frame, 24, 14) || job.innerBand && !innerDollyStripe(frame, job.zoom).Empty() {
			return nil
		}
		for _, d := range job.lenses {
			if d.visible(frame) || d.topVisible(frame) {
				return nil
			}
		}
		for _, i := range job.panels {
			before := plan.PanelLight(i, original[i])
			after := plan.PanelLight(i, frame)
			if after.Mean < before.Mean*.55 || after.Mean > before.Mean*1.6+4 ||
				(obstructed(frame, after) && !obstructed(original[i], before)) {
				return nil
			}
		}
	}
	return b
}

func (s *DollyShot) readIsolated(job markerExposure, after int64, read sampleDolly) (dollySamples, error) {
	id := s.Plan.ids[job.panels[0]]
	// A replay may lose horizon levelling. Retain the angle actually
	// observed on the target sender, not just the requested pitch.
	views, sender := job.route.isolate(id, job.lenses[0].level)
	// An occluder very close to the camera still blocks an isolated
	// replay. Move just beyond it for this exposure only.
	if job.innerBand && !s.keepDollyPose {
		for i := range views {
			if views[i].ID == id {
				pose := &views[i].Pose
				sn, cs := math.Sincos(pose.Rotation.Y * math.Pi / 180)
				down, horizontal := math.Sincos(pose.Rotation.X * math.Pi / 180)
				const step = .105
				pose.Position.X += step * sn * horizontal
				pose.Position.Y -= step * down
				pose.Position.Z += step * cs * horizontal
			}
		}
	}
	// A first-pass blackout can have been corrected on a spare sender.
	// The layout still refers to its original sender, so match by slot.
	index := slices.IndexFunc(s.Plan.slots, func(slot int) bool { return slot%4 == sender })
	if index < 0 {
		return dollySamples{}, fmt.Errorf("カメラの送信元を確認できません")
	}
	path, err := WriteCollageDolly(filepath.Dir(s.FirstPath), views, job.route.ids)
	if err != nil {
		return dollySamples{}, err
	}
	defer os.Remove(path.Path)
	return read(path.Path, []int{index}, after)
}

// At most one shared background pass and one isolated exposure per
// affected view. A failed check never discards an original or causes a
// partial replacement of repeated panels.
func (s *DollyShot) clearMarkers(ctx context.Context, plan *collage.Plan, images []image.Image, end int64, read sampleDolly, log string) (int64, error) {
	if s.FirstPath == "" || len(s.Views) < 2 {
		return end, ctx.Err()
	}
	jobs := s.markerExposures(plan, images)
	if len(jobs) == 0 {
		return end, ctx.Err()
	}
	if ctx.Err() != nil || s.checkPlayer(log, "marker_before") != nil {
		return end, ctx.Err()
	}
	backgrounds, last := s.readBackground(jobs, images, end, read, log)
	backgroundEnd := last
	var cleared, restored, kept []string
	for _, job := range jobs {
		if ctx.Err() != nil {
			return end, ctx.Err()
		}
		i := job.panels[0]
		if frame := backgrounds[i]; frame != nil {
			for _, panel := range job.panels {
				images[panel] = frame
				restored = append(restored, fmt.Sprint(panel+1))
			}
			AppendDiagnosticLog(log, "collage dolly marker: panel=%d lenses=%d background=true cleared=true", i+1, len(job.lenses))
			end = max(end, backgroundEnd)
			continue
		}
		var frame *image.RGBA
		if s.checkPlayer(log, "marker_before") == nil {
			samples, err := s.readIsolated(job, last, read)
			if err == nil && samples.end > last && s.checkPlayer(log, "marker_after") == nil {
				frame = job.clean(plan, images, samples)
			}
			last = max(last, samples.end)
			AppendDiagnosticLog(log, "collage dolly marker: panel=%d lenses=%d cleared=%t error=%v", i+1, len(job.lenses), frame != nil, err)
		}
		if ctx.Err() != nil {
			return end, ctx.Err()
		}
		for _, panel := range job.panels {
			if frame != nil {
				images[panel] = frame
				end = last
				cleared = append(cleared, fmt.Sprint(panel+1))
			} else {
				kept = append(kept, fmt.Sprint(panel+1))
			}
		}
	}
	if len(restored) > 0 {
		s.Feedback = strings.TrimSpace(s.Feedback + "　枠" + strings.Join(restored, "・") + "のカメラの映り込みを別撮りの背景で補正")
	}
	if len(cleared) > 0 {
		s.Feedback = strings.TrimSpace(s.Feedback + "　枠" + strings.Join(cleared, "・") + "はカメラの映り込みを避けて再撮影")
	}
	if len(kept) > 0 {
		s.Feedback = strings.TrimSpace(s.Feedback + "　枠" + strings.Join(kept, "・") + "はカメラの映り込みを確認、元の画像を維持")
	}
	return end, ctx.Err()
}

// On a throttled client, the fast stop interval may be shorter than one
// game frame. Only shorten a marker retake when the camera has actually
// left its last observed position and both stop replies are current.
func (f CameraFeedback) beforeMarkerStop() cameraMove {
	if f.Pose == nil || f.DollyStopConfirmedSince == nil {
		return cameraMove{}
	}
	pose, at, _ := f.Pose()
	if age := time.Since(at); age < 0 || age > 2*time.Second {
		return cameraMove{}
	}
	return f.beginMove(pose)
}

func (f CameraFeedback) markerStopped(before cameraMove) bool {
	if before.sent.IsZero() || f.DollyStopConfirmedSince == nil || !f.DollyStopConfirmedSince(before.sent) {
		return false
	}
	got, fresh := f.positionAfter(before)
	if !fresh {
		return false
	}
	delta := cameraDistance(got, before.pose.Position)
	return isFiniteFloat64(delta) && delta > .05
}

func (s *DollyShot) finishViews(ctx context.Context, cfg Config, l collage.Layout, fast bool, active passInput) func(*collage.Plan, []image.Image, int64) (int64, error) {
	return func(plan *collage.Plan, images []image.Image, end int64) (int64, error) {
		// Give the extra reads a bounded budget independent of parking.
		retry, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		read := s.sampleAfterStop(retry, cfg, l, dollyReload{fast: fast, marker: &s.Camera}, active)
		end, err := s.clearMarkers(ctx, plan, images, end, read, cfg.DiagnosticLogPath)
		if err == nil {
			s.clearIdleMarkers(plan, images, cfg.DiagnosticLogPath)
			s.trimDollyStripes(plan, images, cfg.DiagnosticLogPath)
		}
		return end, err
	}
}

// A receiver reconnect can give a newer timestamp but a dark or
// unrelated image. Do not trade away a valid set during the warm read.
func validMarkerRefresh(plan *collage.Plan, before, after []image.Image) bool {
	if len(before) != len(after) {
		return false
	}
	for i, prev := range before {
		next := after[i]
		if !dollyFrameWithin(prev, next, 24, 20) || (obstructed(next, plan.PanelLight(i, next)) && !obstructed(prev, plan.PanelLight(i, prev))) {
			return false
		}
	}
	return true
}
