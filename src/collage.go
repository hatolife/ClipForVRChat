package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func (a *App) ChooseCollageFile() (string, error) {
	a.mu.Lock()
	d := a.desktop
	a.mu.Unlock()
	if d == nil {
		return "", errDesktopNotReady
	}
	return d.ChooseImage()
}

func collagePreview(img image.Image) (string, error) {
	enc, err := appcore.EncodeImage(appcore.ResizeToFit(img, 960, 720), "jpeg", 90)
	if err != nil {
		return "", err
	}
	return "data:" + enc.Mime + ";base64," + base64.StdEncoding.EncodeToString(enc.Data), nil
}

func (a *App) PreviewCollage(l collage.Layout) (string, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return "", err
	}
	img, err := appcore.RenderFiles(l, cfg.Image.MaxInputMB, true)
	if err != nil {
		return "", err
	}
	return collagePreview(img)
}

func (a *App) ExportCollage(l collage.Layout) (appcore.Result, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return appcore.Result{}, err
	}
	img, err := appcore.RenderFiles(l, cfg.Image.MaxInputMB, false)
	if err != nil {
		return appcore.Result{}, err
	}
	return a.saveCollage(cfg, img)
}

func (a *App) saveCollage(cfg appcore.Config, img image.Image) (appcore.Result, error) {
	if !cfg.Output.SaveLocal && !cfg.Output.UploadDiscord {
		return appcore.Result{}, fmt.Errorf("共通設定で保存または投稿を有効にしてください")
	}
	cfg = cfg.ForSource(appcore.SourceManual)
	result := appcore.Processor{Config: cfg}.ProcessCollage(img)
	results := []appcore.Result{result}
	appcore.AnnotateResultsWithVRChatContext(cfg, results)
	a.mu.Lock()
	defer a.mu.Unlock()
	history, err := cfg.HistoryOutputs().AddResults(appcore.HistoryPath(a.configPath), results)
	if err != nil {
		return result, err
	}
	a.state.History = history
	a.state.Results = append(results, a.state.Results...)
	return results[0], copySingleURLIfNeeded(cfg, results)
}

// The sender detected in the Dolly editor is a hint for auto-selection only.
// Keep an explicit sender when switching to sequential capture.
func collageCaptureConfig(cfg appcore.Config, l collage.Layout, views []appcore.CameraViewConfig, detected string) appcore.Config {
	cfg.AutoCapture.Views = views
	stream := &cfg.AutoCapture.Stream
	if sender := strings.TrimSpace(detected); cfg.AutoCapture.Capture.Mode == "stream" && stream.SpoutAutoSelect && sender != "" {
		stream.SpoutSenderName = sender
		stream.SpoutAutoSelect = false
	}
	cfg.ScheduledSpout = nil // この1回は定期撮影の方式にかかわらず順次撮影する。
	cfg.ScheduledCollage = &l
	return cfg
}

func (a *App) CaptureCollage(l collage.Layout, views []appcore.CameraViewConfig, sender string, stopDolly bool) ([]appcore.Result, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return nil, err
	}
	if _, err = l.Compile(); err != nil {
		return nil, err
	}
	cfg = collageCaptureConfig(cfg, l, views, sender)
	release, done, err := a.reserveCollageJob()
	if err != nil {
		return nil, err
	}
	if stopDolly {
		a.EndCollageLoop()
		if err = appcore.SetCollagePlayback(cfg.AutoCapture.OSC, false); err != nil {
			release()
			done()
			return nil, err
		}
		time.Sleep(200 * time.Millisecond)
	}
	defer done()
	defer release()
	return a.executeAutoCaptureTest(cfg, "", release)
}

type streamState struct {
	mu      sync.Mutex
	session *appcore.CollageStream
	idle    *time.Timer
}

func (s *streamState) closeLocked() {
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	if s.session != nil {
		s.session.Close()
		s.session = nil
	}
}

func (a *App) StopCollageStream() {
	a.stream.mu.Lock()
	defer a.stream.mu.Unlock()
	a.stream.closeLocked()
}

type CollageFrame struct {
	parkingNotice string          // Local timer feedback. Never sent with an image.
	Senders       []string        `json:"senders,omitempty"`
	Backup        string          `json:"backup,omitempty"`
	Preview       string          `json:"preview"`
	DifferenceMS  int64           `json:"differenceMs"`
	DollyFeedback string          `json:"dollyFeedback,omitempty"`
	Result        *appcore.Result `json:"result,omitempty"`
}

func (a *App) SpoutCollage(l collage.Layout, live bool) (CollageFrame, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return CollageFrame{}, err
	}
	s := &a.stream
	s.mu.Lock()
	defer s.mu.Unlock()
	if !live {
		s.closeLocked()
	}
	if s.session == nil {
		s.session, err = appcore.NewCollageStream(a.captureContext(), cfg.AutoCapture.Stream, l, live)
		if err != nil {
			return CollageFrame{}, err
		}
	}
	if !live {
		defer s.closeLocked()
	}
	var keep func([]image.Image)
	if !live {
		keep = a.keepInputs(l)
	}
	img, delta, err := s.session.FrameWithPreview(keep)
	if err != nil {
		s.closeLocked()
		return CollageFrame{}, err
	}
	a.noteSpoutFrame()
	frame := CollageFrame{DifferenceMS: delta}
	frame.Preview, err = collagePreview(img)
	if err != nil {
		s.closeLocked()
		return CollageFrame{}, err
	}
	if live {
		if s.idle != nil {
			s.idle.Stop()
		}
		var timer *time.Timer
		timer = time.AfterFunc(10*time.Second, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.idle == timer {
				s.closeLocked()
			}
		})
		s.idle = timer
	} else {
		result, e := a.saveCollage(cfg, img)
		frame.Result = &result
		err = e
	}
	return frame, err
}

// Resolve every selected view against the same snapshot. Dolly's own local
// origin need not coincide with the AvatarBeacon head or a manual basis.
func (a *App) resolveCollageViews(cfg appcore.Config, views []appcore.CameraViewConfig, ids []string, setup *appcore.DollySetup) ([]appcore.CameraViewConfig, error) {
	selected := make(map[string]bool)
	for _, id := range ids {
		selected[id] = true
	}
	result := append([]appcore.CameraViewConfig(nil), views...)
	ready := false
	for i, v := range result {
		if !selected[v.ID] {
			continue
		}
		if v.CoordinateSpace == "player_local" && !ready {
			var err error
			cfg, err = a.link.PrepareCameraMove(cfg, v)
			if err != nil {
				return nil, err
			}
			if cfg.AutoCapture.PlayerLocal.BasisSource == appcore.PlayerLocalBasisSourceAvatarOSC {
				basis := cfg.AutoCapture.PlayerLocal.BasisPose
				setup.Basis = &basis
			}
			ready = true
		}
		pose, err := appcore.ResolveCameraViewPose(cfg.AutoCapture, v)
		if err != nil {
			return nil, err
		}
		result[i].Pose = pose
		result[i].CoordinateSpace = "world"
	}
	return result, nil
}

// PrepareCollageDolly always offers a file for manual import if OSC setup fails.
func (a *App) PrepareCollageDolly(ids []string, start, alreadySaved, autoLoop bool, views []appcore.CameraViewConfig, nativeLocal bool, previous string) (appcore.DollySetup, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return appcore.DollySetup{}, err
	}
	var snapshot appcore.DollySetup
	if !nativeLocal {
		views, err = a.resolveCollageViews(cfg, views, ids, &snapshot)
		if err != nil {
			return appcore.DollySetup{}, fmt.Errorf("通常撮影の基準を取得できません。AvatarBeacon・手動基準を確認するか「Dollyローカル」を選択してください: %w", err)
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return appcore.DollySetup{}, err
	}
	first := ids
	pair := preparedPair{plan: appcore.PlanFixedDolly(ids), views: views}
	if pair.plan != nil && len(pair.plan.Second) > 0 {
		if !start {
			return snapshot, fmt.Errorf("2回撮影は「撮影準備」から開始してください")
		}
		first = pair.plan.First
	}
	setup, err := appcore.WriteCollageDolly(filepath.Join(dir, "ClipForVRChat", "CameraPaths"), views, first)
	setup.Basis = snapshot.Basis
	if err != nil || !start {
		return setup, err
	}
	release, done, err := a.reserveAutoCaptureJob()
	if err != nil {
		return setup, err
	}
	defer done()
	defer release()
	if previous != "" {
		if err := a.replaceCollagePath(previous, &setup); err != nil {
			_ = os.Remove(setup.Path)
			return appcore.DollySetup{}, err
		}
		err = appcore.ReloadCollageDolly(a.captureContext(), cfg.AutoCapture.OSC, setup.Path)
	} else {
		err = a.startDolly(cfg, &setup, alreadySaved)
	}
	if err != nil {
		setup.Warning = err.Error()
	} else {
		a.collageParked.Store(false)
		a.dollyMu.Lock()
		a.dollyPath = setup.Path
		pair.started = time.Now()
		a.dollyPair = pair
		if autoLoop {
			a.dollyLoop = collageLoop{started: time.Now(), cfg: cfg.AutoCapture.OSC}
		}
		a.dollyMu.Unlock()
	}
	return setup, nil
}

// Never let a stale editor write to a supplied path or restart a stopped Dolly.
func (a *App) replaceCollagePath(previous string, setup *appcore.DollySetup) error {
	a.dollyMu.Lock()
	defer a.dollyMu.Unlock()
	if previous == "" || a.dollyPath != previous {
		return fmt.Errorf("Dollyが停止したため追従を終了しました。再開するには「撮影準備」を押してください")
	}
	if err := os.Rename(setup.Path, a.dollyPath); err != nil {
		return err
	}
	setup.Path = a.dollyPath
	a.dollyPath = ""
	a.dollyLoop = collageLoop{}
	return nil
}

func (a *App) StopCollageDolly() error {
	a.EndCollageLoop()
	cfg, err := a.LoadConfig()
	if err != nil {
		return err
	}
	return appcore.SetCollagePlayback(cfg.AutoCapture.OSC, false)
}

// PreviewSpoutCollage does not save, send to Discord, or create an OBS sender.
func (a *App) PreviewSpoutCollage(l collage.Layout) (CollageFrame, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return CollageFrame{}, err
	}
	s, err := appcore.NewCollageStream(a.captureContext(), cfg.AutoCapture.Stream, l, false)
	if err != nil {
		return CollageFrame{}, err
	}
	defer s.Close()
	img, delta, err := s.FrameWithPreview(a.keepInputs(l))
	if err != nil {
		return CollageFrame{}, err
	}
	a.noteSpoutFrame()
	preview, err := collagePreview(img)
	return CollageFrame{Preview: preview, DifferenceMS: delta}, err
}

func (a *App) startDolly(cfg appcore.Config, setup *appcore.DollySetup, alreadySaved bool) error {
	return a.configureDolly(a.captureContext(), cfg, setup, alreadySaved, appcore.StartCollageDolly)
}

func (a *App) configureDolly(ctx context.Context, cfg appcore.Config, setup *appcore.DollySetup, alreadySaved bool, action func(context.Context, appcore.AutoCaptureOSCConfig, *appcore.DollySetup, <-chan string) error) error {
	a.EndCollageLoop()
	var exports chan string
	if !alreadySaved {
		exports = make(chan string, 1)
		a.dollyMu.Lock()
		a.dollyExports = exports
		a.dollyMu.Unlock()
		defer func() { a.dollyMu.Lock(); a.dollyExports = nil; a.dollyMu.Unlock() }()
	}
	return action(ctx, cfg.AutoCapture.OSC, setup, exports)
}
