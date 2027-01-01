package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// Both passes use the same already-resolved AvatarBeacon snapshot.
type preparedPair struct {
	plan    *appcore.DollyPair
	views   []appcore.CameraViewConfig
	started time.Time
}

func (a *App) dollyZoom() (float64, time.Time, uint64) {
	sample := a.link.CameraReply("/usercamera/Zoom")
	if !sample.HasFloat {
		return 0, time.Time{}, 0
	}
	return sample.Float, sample.ReceivedAt, sample.Sequence
}

func (a *App) CaptureDollyPair(l collage.Layout, previous string, preview, fast bool) (CollageFrame, error) {
	var frame CollageFrame
	release, done, err := a.reserveCollageJob()
	if err != nil {
		return frame, err
	}
	defer done()
	defer release()
	cfg, err := a.LoadConfig()
	if err != nil {
		return frame, err
	}

	a.dollyMu.Lock()
	path, pair := a.dollyPath, a.dollyPair
	loop := a.dollyLoop
	a.dollyMu.Unlock()
	if path == "" || previous != path {
		return frame, fmt.Errorf("Dollyの撮影準備をやり直してください")
	}
	if err = pair.plan.Validate(l); err != nil {
		return frame, err
	}
	shot := appcore.DollyShot{Plan: pair.plan, Views: pair.views, FirstPath: path, ReadZoom: a.dollyZoom, Camera: a.link.CameraFeedback(cfg), FirstPlayedAt: pair.started}
	if len(pair.plan.Second) > 0 {
		second, err := appcore.WriteCollageDolly(filepath.Dir(path), pair.views, pair.plan.Second)
		if err != nil {
			return frame, err
		}
		defer os.Remove(second.Path)
		shot.SecondPath = second.Path
	}

	a.dollyMu.Lock()
	if a.dollyPath != path {
		a.dollyMu.Unlock()
		return frame, fmt.Errorf("Dollyが停止しました")
	}
	a.dollyLoop = collageLoop{}
	a.dollyMu.Unlock()

	img, delta, captureErr := shot.Capture(a.captureContext(), cfg, l, fast, a.keepInputs(l))
	// Restore the prepared route even if pass two or a reshoot failed.
	if shot.Switched {
		if err = appcore.ReloadCollageDolly(a.captureContext(), cfg.AutoCapture.OSC, path); err != nil {
			a.EndCollageLoop()
			return frame, errors.Join(captureErr, fmt.Errorf("Dollyの復元に失敗しました。再準備してください: %w", err))
		}
		if !loop.started.IsZero() {
			loop.started = time.Now()
		}
	}
	a.dollyMu.Lock()
	if shot.Switched {
		a.dollyPath = path
		a.dollyPair.started = time.Now()
	}
	if a.dollyPath == path {
		a.dollyLoop = loop
	}
	a.dollyMu.Unlock()
	if captureErr != nil {
		return frame, captureErr
	}
	frame, err = a.finishDollyImage(cfg, img, delta, preview)
	frame.DollyFeedback = shot.Feedback
	return frame, err
}

func (a *App) finishDollyImage(cfg appcore.Config, img image.Image, delta int64, preview bool) (CollageFrame, error) {
	a.noteSpoutFrame()
	frame := CollageFrame{DifferenceMS: delta}
	var err error
	frame.Preview, err = collagePreview(img)
	if err != nil || preview {
		return frame, err
	}
	result, err := a.saveCollage(cfg, img)
	frame.Result = &result
	return frame, err
}
