package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

// currentShotLocked はいまのカメラを、元にする構図と同じ基準の位置へ直して返す。
func (a *App) currentShotLocked(cfg appcore.Config, viewID string, failure string) (appcore.CameraViewConfig, vrclink.CameraShot, error) {
	shot, err := a.link.FreshCameraShot(cfg)
	if err != nil {
		return appcore.CameraViewConfig{}, shot, err
	}
	view, ok := appcore.CameraViewByID(cfg.AutoCapture.Views, viewID)
	if !ok {
		return view, shot, fmt.Errorf("構図が見つかりません: %s", viewID)
	}
	if view.CoordinateSpace == "player_local" {
		basisPose, err := a.link.FreshPlayerBasis(cfg)
		if err != nil {
			return view, shot, fmt.Errorf("%s: %w", failure, err)
		}
		shot.Pose = appcore.InverseTransformPlayerLocalPose(basisPose, shot.Pose)
	}
	return view, shot, nil
}

func (a *App) SaveCurrentCameraPoseToView(viewID string) (appcore.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.state.Config
	cfg.Normalize()
	viewID = strings.TrimSpace(viewID)
	_, shot, err := a.currentShotLocked(cfg, viewID, "player_local構図を保存できません")
	if err != nil {
		return cfg, err
	}
	for i := range cfg.AutoCapture.Views {
		if cfg.AutoCapture.Views[i].ID == viewID {
			cfg.AutoCapture.Views[i].ApplyShot(shot.Pose, shot.Zoom, shot.Exposure)
			break
		}
	}
	if err := a.saveAutoCaptureConfigFromSettingsLocked(cfg); err != nil {
		return cfg, err
	}
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture pose saved to view=%q", viewID)
	return a.state.Config, nil
}

func (a *App) AddCurrentCameraPoseAsView(viewID string) (appcore.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.state.Config
	cfg.Normalize()
	viewID = strings.TrimSpace(viewID)
	source, shot, err := a.currentShotLocked(cfg, viewID, "player_local構図を追加できません")
	if err != nil {
		return cfg, err
	}
	view := appcore.NewCameraViewFrom(cfg.AutoCapture.Views, source)
	view.ApplyShot(shot.Pose, shot.Zoom, shot.Exposure)
	cfg.AutoCapture.Views = append(cfg.AutoCapture.Views, view)
	if err := a.saveAutoCaptureConfigFromSettingsLocked(cfg); err != nil {
		return cfg, err
	}
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture pose saved as new view=%q source_view_id=%q coordinate_space=%q", view.ID, viewID, source.CoordinateSpace)
	return a.state.Config, nil
}

func (a *App) SaveCurrentCameraPoseAsPlayerBasis() (appcore.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.state.Config
	cfg.Normalize()
	shot, err := a.link.FreshCameraShot(cfg)
	if err != nil {
		return cfg, err
	}
	cfg.AutoCapture.PlayerLocal.BasisPose = shot.Pose
	cfg.AutoCapture.PlayerLocal.Calibrated = true
	cfg.AutoCapture.PlayerLocal.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := a.saveAutoCaptureConfigFromSettingsLocked(cfg); err != nil {
		return cfg, err
	}
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture player_local basis saved")
	return a.state.Config, nil
}

func (a *App) ResetCameraPoseToDefault(viewID string) (appcore.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.state.Config
	cfg.Normalize()
	viewID = strings.TrimSpace(viewID)
	defaultView, ok := appcore.DefaultCameraViewByID(viewID)
	if !ok {
		return cfg, fmt.Errorf("初期位置が定義されていない構図です: %s", viewID)
	}
	found := false
	for i := range cfg.AutoCapture.Views {
		if cfg.AutoCapture.Views[i].ID != viewID {
			continue
		}
		cfg.AutoCapture.Views[i].Pose = defaultView.Pose
		cfg.AutoCapture.Views[i].Zoom = defaultView.Zoom
		cfg.AutoCapture.Views[i].CoordinateSpace = defaultView.CoordinateSpace
		cfg.AutoCapture.Views[i].Calibrated = false
		found = true
		break
	}
	if !found {
		return cfg, fmt.Errorf("構図が見つかりません: %s", viewID)
	}
	if err := a.saveAutoCaptureConfigFromSettingsLocked(cfg); err != nil {
		return cfg, err
	}
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture pose reset to default view=%q", viewID)
	return a.state.Config, nil
}

func (a *App) ResetCameraViewsToDefaults() (appcore.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg := a.state.Config
	cfg.Normalize()
	cfg.AutoCapture.Views = appcore.DefaultCameraViews()
	if err := a.saveAutoCaptureConfigFromSettingsLocked(cfg); err != nil {
		return cfg, err
	}
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "auto-capture views reset to defaults")
	return a.state.Config, nil
}

func (a *App) MoveCameraToView(viewID string) error {
	release, done, lockErr := a.reserveAutoCaptureJob()
	if lockErr != nil {
		return lockErr
	}
	defer done()
	defer release()
	a.mu.Lock()
	cfg := a.state.Config
	cfg.Normalize()
	cfg.DiagnosticLogPath = appcore.DiagnosticLogPath(a.configPath)
	if view, ok := appcore.CameraViewByID(cfg.AutoCapture.Views, viewID); ok && view.CoordinateSpace == "player_local" {
		var err error
		cfg, err = a.link.PrepareCameraMove(cfg, view)
		if err != nil {
			a.state.Message = "カメラ移動に失敗しました: " + err.Error()
			a.mu.Unlock()
			return err
		}
	}
	a.mu.Unlock()
	if err := appcore.MoveUserCameraToView(context.Background(), cfg, viewID); err != nil {
		a.mu.Lock()
		a.state.Message = "カメラ移動に失敗しました: " + err.Error()
		a.mu.Unlock()
		return err
	}
	a.mu.Lock()
	a.state.Message = "カメラを構図の位置へ移動しました。"
	a.mu.Unlock()
	return nil
}

func (a *App) ResetCameraOSC() error {
	release, done, lockErr := a.reserveAutoCaptureJob()
	if lockErr != nil {
		return lockErr
	}
	defer done()
	defer release()
	a.mu.Lock()
	cfg := a.state.Config
	cfg.Normalize()
	cfg.DiagnosticLogPath = appcore.DiagnosticLogPath(a.configPath)
	a.mu.Unlock()
	if err := appcore.ResetUserCameraOSC(context.Background(), cfg); err != nil {
		a.mu.Lock()
		a.state.Message = "カメラOSCリセットに失敗しました: " + err.Error()
		a.mu.Unlock()
		return err
	}
	a.mu.Lock()
	a.state.Message = "カメラOSCをリセットしました。"
	a.mu.Unlock()
	return nil
}

func (a *App) CheckSpoutHelper() appcore.SpoutHelperStatus {
	a.mu.Lock()
	cfg := a.state.Config
	cfg.Normalize()
	cfg.DiagnosticLogPath = appcore.DiagnosticLogPath(a.configPath)
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return appcore.CheckSpoutHelper(ctx, cfg.AutoCapture.Stream, cfg.DiagnosticLogPath)
}

func (a *App) ListSpoutSenders() appcore.SpoutHelperStatus {
	a.mu.Lock()
	cfg := a.state.Config
	cfg.Normalize()
	cfg.DiagnosticLogPath = appcore.DiagnosticLogPath(a.configPath)
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := appcore.ListSpoutSenders(ctx, cfg.AutoCapture.Stream, cfg.DiagnosticLogPath)
	if err != nil {
		return appcore.SpoutHelperStatus{Available: true, Message: err.Error(), Senders: result.Senders}
	}
	message := fmt.Sprintf("%d件のSpout senderを検出しました。", len(result.Senders))
	if len(result.Senders) == 0 {
		message = "Spoutの送信元がありません。VRChatのストリームカメラで「Spoutストリーム」をオンにしてください。"
	}
	return appcore.SpoutHelperStatus{Available: true, Message: message, Senders: result.Senders, SendersChecked: true}
}

func (a *App) TestAutoCaptureView(viewID string) ([]appcore.Result, error) {
	release, done, err := a.reserveAutoCaptureJob()
	if err != nil {
		return nil, err
	}
	defer done()
	defer release()
	cfg := a.currentConfig()
	cfg.ScheduledCollage = nil // A view test never captures the schedule's other panels.
	viewID = strings.TrimSpace(viewID)
	if viewID == "" {
		return nil, fmt.Errorf("構図を指定してください")
	}
	cfg.Normalize()
	found := false
	for i, v := range cfg.AutoCapture.Views {
		enabled := v.ID == viewID
		found = found || enabled
		cfg.AutoCapture.Views[i].Enabled = enabled
	}
	if !found {
		return nil, fmt.Errorf("構図が見つかりません: %s", viewID)
	}
	return a.executeAutoCaptureTest(cfg, viewID, release)
}

func (a *App) executeAutoCaptureTest(cfg appcore.Config, viewID string, release func()) ([]appcore.Result, error) {
	cfg, err := a.link.PrepareCapture(cfg)
	if err != nil {
		return nil, err
	}
	cfg.DiagnosticLogPath = appcore.DiagnosticLogPath(a.configPath)
	runner := a.captureRunner(cfg, release)
	runner.Config.AutoCapture.Schedule.Enabled = false
	if viewID != "" && cfg.AutoCapture.Capture.Mode == "stream" && cfg.AutoCapture.Stream.DebugRecordingEnabled {
		runner.Config.AutoCapture.Stream.DebugRecordingDirectory = spoutDebugRecordingDir(cfg.AutoCapture.Output.Directory, viewID)
		appcore.AppendDiagnosticLog(cfg.DiagnosticLogPath, "spout debug recording enabled for test capture: view_id=%q dir=%q frames=%d", viewID, runner.Config.AutoCapture.Stream.DebugRecordingDirectory, cfg.AutoCapture.Stream.DebugFrameCount)
	}
	if a.photoSuppression.Begin(cfg) {
		defer a.photoSuppression.End()
		runner.ReserveSourcePath = a.photoSuppression.Reserve
	}
	results, err := appcore.RunCollageBatch(a.captureContext(), runner, appcore.AutoCaptureRunner.RunOnce)
	release()

	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.state.Message = "自動撮影テストに失敗しました: " + err.Error()
		return results, err
	}
	visible := autoCaptureVisibleResults(results)
	a.finishAutoCaptureResultsLocked(cfg, visible)
	if len(visible) > 0 {
		a.state.Results = append(visible, a.state.Results...)
		if history, historyErr := cfg.HistoryOutputs().AddResults(appcore.HistoryPath(a.configPath), visible); historyErr == nil {
			a.state.History = history
		}
		a.state.Message = fmt.Sprintf("自動撮影テストで%d件撮影しました。", len(visible))
	} else {
		a.state.Message = summarizeAutoCaptureErrors(results)
	}
	return results, nil
}

func spoutDebugRecordingDir(outputDir string, viewID string) string {
	baseDir := strings.TrimSpace(outputDir)
	if baseDir == "" {
		baseDir = appcore.DefaultAutoCaptureDirectory()
	}
	viewPart := sanitizeDebugPathPart(viewID)
	if viewPart == "" {
		viewPart = "view"
	}
	return filepath.Join(baseDir, "spout-debug", time.Now().Format("20060102_150405")+"_"+viewPart)
}

func sanitizeDebugPathPart(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= 80 {
			break
		}
	}
	return strings.Trim(b.String(), "_")
}
