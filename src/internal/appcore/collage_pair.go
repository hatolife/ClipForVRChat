package appcore

import (
	"context"
	"fmt"
	"image"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// Keep all four paths alive. Pass two needs one to three new views.
type DollyPair struct {
	// Only a temporary fast shot that failed before switching retries
	// with one group of receivers at a time.
	SeparateInputs  bool
	keep            func([]image.Image)
	check           dollyCheck
	spare           *dollySpare
	unconfirmedZoom bool
	waitFirst       func() error
	mainMoved       func() bool
	First, Second   []string
	ids             []string
	slots           []int
}

func PlanDollyPair(ids []string) *DollyPair {
	plan := PlanFixedDolly(ids)
	if plan == nil || len(plan.Second) == 0 {
		return nil
	}
	return plan
}

// PlanFixedDolly records the sender order even for a single pass. A prepared
// shot must not switch routes when the editor is showing unrelated inputs.
func PlanFixedDolly(ids []string) *DollyPair {
	if len(ids) < 2 || len(ids) > 7 {
		return nil
	}
	var unique []string
	slots := make([]int, len(ids))
	for i, id := range ids {
		j := slices.Index(unique, id)
		if j < 0 {
			j = len(unique)
			unique = append(unique, id)
		}
		slots[i] = j
	}
	if len(unique) <= 4 {
		return &DollyPair{First: slices.Clone(ids), ids: slices.Clone(ids), slots: slots}
	}
	second := slices.Clone(unique[:4])
	copy(second, unique[4:])
	return &DollyPair{First: unique[:4], Second: second, ids: slices.Clone(ids), slots: slots}
}

var dollySenderPattern = regexp.MustCompile("(?i)^VRC(hat)?[ _-]*Sender[ _-]*([1-4])$")

func (p *DollyPair) Validate(l collage.Layout) error {
	if p == nil || len(l.Panels) != len(p.ids) {
		return fmt.Errorf("撮影準備をやり直してください")
	}
	names := [4]string{}
	for i, panel := range l.Panels {
		slot := p.slots[i] % 4
		match := dollySenderPattern.FindStringSubmatch(strings.TrimSpace(panel.Sender))
		if panel.View != p.ids[i] || match == nil || match[2] != strconv.Itoa(slot+1) || (names[slot] != "" && names[slot] != panel.Sender) {
			return fmt.Errorf("枠%dの構図またはSenderが撮影準備時と異なります。再準備してください", i+1)
		}
		names[slot] = panel.Sender
	}
	return nil
}

// Return a per-shot copy so the persistent route never retains frames.
func (p DollyPair) WithPreview(keep func([]image.Image)) *DollyPair {
	p.keep = keep
	return &p
}

type passInput interface {
	readFrames(...string) ([]image.Image, int64, int64, error)
	Close()
}

type openPass func(collage.Layout) (passInput, error)

func (p *DollyPair) capture(ctx context.Context, l collage.Layout, open openPass, change func() error, retry func(string) error) (*image.RGBA, int64, error) {
	if err := p.Validate(l); err != nil {
		return nil, 0, err
	}
	plan, err := l.Compile()
	if err != nil {
		return nil, 0, err
	}
	first, err := open(l)
	if err != nil {
		return nil, 0, err
	}
	var second passInput
	defer func() {
		// Both sets own independent helpers. Join both before the caller
		// can park or return the camera to a scheduled job.
		var wg sync.WaitGroup
		if first != nil {
			wg.Go(first.Close)
		}
		if second != nil {
			second.Close()
		}
		wg.Wait()
	}()
	openSecond := func() error {
		next, e := open(p.secondLayout(l))
		if e == nil {
			second = next
		}
		return e
	}
	// Prime both groups before sampling unless the first group stalled.
	if !p.SeparateInputs {
		if err = openSecond(); err != nil {
			return nil, 0, err
		}
	}
	// Starting up to seven GPU receivers takes time. Let the last processes
	// initialize before the first request so startup doesn't stretch the gap.
	if retry != nil && !sleepContext(ctx, 420*time.Millisecond) {
		return nil, 0, ctx.Err()
	}
	if p.waitFirst != nil {
		if err = p.waitFirst(); err != nil {
			return nil, 0, err
		}
	}
	images, begin, lastFirst, err := first.readFrames()
	if err != nil {
		return nil, 0, fmt.Errorf("1回目: %w", err)
	}
	if p.mainMoved != nil && p.mainMoved() {
		return nil, 0, ErrDollyMoved
	}
	// Confirm obstructions while the first route is still playing. A
	// correction can either finish here or join the next stationary route.
	if p.check != nil {
		lastFirst, err = p.check(plan, images, lastFirst, 0, first)
		if err != nil {
			return nil, 0, err
		}
	}
	if p.SeparateInputs {
		// Finish every first-pass correction on its original sender. No
		// receiver from this group is needed while the next one starts.
		first.Close()
		first = nil
		if err = openSecond(); err != nil {
			return nil, 0, err
		}
	}
	if err = change(); err != nil {
		return nil, 0, err
	}
	extra, firstSecond, end, err := p.readNext(ctx, l, first, second, images, lastFirst)
	if err != nil {
		return nil, 0, fmt.Errorf("2回目: %w", err)
	}
	// A sender may deliver a fresh frame of the previous route. Do not
	// publish it to the preview cache or composite, even during recovery.
	var reason string
	if retry != nil {
		reason = p.retryReason(images, extra, lastFirst, firstSecond)
	}
	if reason == "" && p.spare.pending() && !p.spare.accept() {
		reason = "unconfirmed_correction"
	}
	if reason != "" {
		// A receiver that has already sampled the old route can keep a
		// buffered frame for the main camera across a new Dolly import.
		second.Close()
		second = nil
		if p.spare.pending() {
			lastFirst = max(lastFirst, end, p.spare.samples.end)
			// A delayed or displaced route needs one complete replay.
			// Only a failed correction on a valid route needs to be split.
			if reason == "unconfirmed_correction" {
				lastFirst = p.spare.separate(lastFirst)
			}
		}
		if err = retry(reason); err != nil {
			return nil, 0, err
		}
		if err = openSecond(); err != nil {
			return nil, 0, fmt.Errorf("2回目の再接続: %w", err)
		}
		extra, firstSecond, end, err = p.spare.readSecond(first, second, lastFirst)
		if err != nil {
			return nil, 0, fmt.Errorf("2回目の再受信: %w", err)
		}
		if reason := p.retryReason(images, extra, lastFirst, firstSecond); reason == "camera_moved" {
			return nil, 0, ErrDollyMoved
		} else if reason != "" || (p.spare.pending() && !p.spare.accept()) {
			return nil, 0, ErrDollyUnchanged
		}
	}
	if p.spare.pending() {
		end = max(end, p.spare.samples.end)
	}
	for i, slot := range p.slots {
		if slot >= 4 {
			images[i] = extra[i]
		}
	}
	if p.check != nil {
		end, err = p.check(plan, images, end, 1, second)
		if err != nil {
			return nil, 0, err
		}
	}
	img, err := plan.Render(images)
	if err == nil && p.keep != nil {
		p.keep(images)
	}
	return img, end - begin, err
}

func (p *DollyPair) secondLayout(l collage.Layout) collage.Layout {
	// On pass two subscribe only to senders with new views. The pipe layer
	// deduplicates identical names; pass-one slots retain their original pixels.
	next := l
	next.Panels = slices.Clone(l.Panels)
	firstNew := l.Panels[slices.Index(p.slots, 4)].Sender
	for i, slot := range p.slots {
		if slot < 4 {
			next.Panels[i].Sender = firstNew
		}
	}
	return next
}

func (shot *DollyShot) Capture(ctx context.Context, cfg Config, l collage.Layout, fast bool, keep func([]image.Image)) (*image.RGBA, int64, error) {
	if err := shot.Plan.Validate(l); err != nil {
		return nil, 0, err
	}
	p := shot.Plan.WithPreview(keep)
	p.waitFirst = func() error {
		return shot.waitMain(ctx, p.First[0], shot.FirstPlayedAt, cfg.DiagnosticLogPath)
	}
	if !l.KeepDollyPose {
		warm := fast && len(p.Second) != 0
		if warm && !p.SeparateInputs {
			p.spare = &dollySpare{layout: l, fallback: shot.samplePanels(ctx, cfg, l, false, nil)}
			defer p.spare.close()
		}
		p.check = shot.checkPanels(ctx, cfg, l, warm, p.spare)
	}
	if len(p.Second) == 0 {
		plan, err := l.Compile()
		if err != nil {
			return nil, 0, err
		}
		stream, err := openCollagePipes(ctx, cfg.AutoCapture.Stream, l, plan, false, p.check != nil)
		if err != nil {
			return nil, 0, err
		}
		defer stream.Close()
		if err = p.waitFirst(); err != nil {
			return nil, 0, err
		}
		return stream.frame(keep, p.check)
	}
	switchSecond := func(quick bool) error {
		path := shot.SecondPath
		if p.spare.pending() {
			path = p.spare.path
		}
		zoom := shot.zoomChange()
		if quick {
			p.mainMoved = shot.watchMain(p.Second[0], cfg.DiagnosticLogPath)
		}
		p.unconfirmedZoom = quick && zoom.unconfirmed
		if p.unconfirmedZoom {
			AppendDiagnosticLog(cfg.DiagnosticLogPath, "collage zoom: target=%.2f initial_reply=false resample=true", zoom.target)
		}
		played, err := switchDollyPass(ctx, cfg, path, quick, zoom)
		if err != nil {
			return err
		}
		return shot.waitMain(ctx, p.Second[0], played, cfg.DiagnosticLogPath)
	}
	change := func() error {
		shot.Switched = true
		return switchSecond(fast)
	}
	var retry func(string) error
	if fast {
		p.mainMoved = shot.watchMain(p.First[0], cfg.DiagnosticLogPath)
		retry = func(reason string) error {
			AppendDiagnosticLog(cfg.DiagnosticLogPath, "collage receive: fast_retry=1 reason=%s reconnect=true", reason)
			return switchSecond(false)
		}
	}
	return p.capture(ctx, l, func(layout collage.Layout) (passInput, error) {
		return openCollagePipes(ctx, cfg.AutoCapture.Stream, layout, nil, false, p.check != nil)
	}, change, retry)
}

// Match only unambiguous numbered VRChat inputs, never another app's feed.
func AssignDollyInputs(l collage.Layout, sources []SpoutSenderInfo) bool {
	names := [4]string{}
	seen := [4]bool{}
	for _, s := range sources {
		m := dollySenderPattern.FindStringSubmatch(strings.TrimSpace(s.Name))
		if m == nil {
			continue
		}
		i := m[2][0] - '1'
		if seen[i] {
			names[i] = ""
		} else {
			names[i] = s.Name
		}
		seen[i] = true
	}
	var ids []string
	for i, p := range l.Panels {
		j := slices.Index(ids, p.View)
		if j < 0 {
			j = len(ids)
			ids = append(ids, p.View)
		}
		if names[j%4] == "" {
			return false
		}
		l.Panels[i].Sender = names[j%4]
	}
	return true
}
