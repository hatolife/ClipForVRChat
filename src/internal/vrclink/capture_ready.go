package vrclink

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

// PrepareCapture は撮影の直前に、カメラの状態と基準位置を設定へ反映する。
func (l *Link) PrepareCapture(cfg appcore.Config) (appcore.Config, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cfg.Normalize()
	now := time.Now()
	if cfg.AutoCapture.Restore.Enabled && cfg.AutoCapture.Restore.PreferSnapshot {
		cfg.AutoCapture.Restore.Snapshot = l.latestUserCameraStateLocked(cfg, now)
	}
	source := normalizePlayerLocalBasisSource(cfg.AutoCapture.PlayerLocal.BasisSource)
	if source == appcore.PlayerLocalBasisSourceAvatarOSC {
		snapshot := l.latestAvatarOSCBasisSnapshotLocked(cfg, now)
		fallbackAfter := avatarBeaconAutoFallbackAfter(cfg)
		if cfg.AutoCapture.Capture.AutoEnablePreplaced && snapshot.AutoFallback {
			enableFallback := true
			cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(enableFallback)
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(l.configPath), "avatar osc auto fallback enable applied: enabled=%t status=%q fresh=%t last=%q age_ms=%d threshold_ms=%d err=%q", enableFallback, snapshot.Status, snapshot.Fresh, snapshot.LastReceivedAddress, snapshot.AgeMS, fallbackAfter.Milliseconds(), snapshot.Error)
		} else if cfg.AutoCapture.Capture.AutoDisablePreplaced && snapshot.Fresh {
			cfg.AutoCapture.Capture.PreplacedLocalAnchor = boolPtr(false)
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(l.configPath), "avatar osc auto fallback disable applied: status=%q fresh=%t last=%q age_ms=%d err=%q", snapshot.Status, snapshot.Fresh, snapshot.LastReceivedAddress, snapshot.AgeMS, snapshot.Error)
		} else if snapshot.AutoFallback && !cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(l.configPath), "avatar osc basis unavailable while fallback mode disabled: auto_enable_fallback=false status=%q last=%q age_ms=%d threshold_ms=%d err=%q", snapshot.Status, snapshot.LastReceivedAddress, snapshot.AgeMS, fallbackAfter.Milliseconds(), snapshot.Error)
		}
	}
	if cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(l.configPath), "avatar osc basis resolve skipped: preplaced_local_anchor=true")
		return cfg, nil
	}
	if source != "avatar_osc" {
		return cfg, nil
	}
	pose, err := l.freshPlayerLocalBasisLocked(cfg)
	if err != nil {
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(l.configPath), "avatar osc basis resolve error: source=%q err=%v", source, err)
		return cfg, err
	}
	cfg.AutoCapture.PlayerLocal.BasisPose = pose
	cfg.AutoCapture.PlayerLocal.Calibrated = true
	if snapshot := l.latestPlayerLocalBasisLocked(cfg, now); snapshot.UpdatedAt != "" {
		cfg.AutoCapture.PlayerLocal.UpdatedAt = snapshot.UpdatedAt
	} else {
		cfg.AutoCapture.PlayerLocal.UpdatedAt = now.Format(time.RFC3339)
	}
	return cfg, nil
}

// PrepareCameraMove はカメラを構図へ動かす前に、基準位置を設定へ反映する。
func (l *Link) PrepareCameraMove(cfg appcore.Config, view appcore.CameraViewConfig) (appcore.Config, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	source := normalizePlayerLocalBasisSource(cfg.AutoCapture.PlayerLocal.BasisSource)
	logPath := appcore.DiagnosticLogPath(l.configPath)
	if source != appcore.PlayerLocalBasisSourceAvatarOSC {
		appcore.AppendDiagnosticLog(logPath, "auto-capture move camera player_local basis source: view_id=%q view_name=%q source=%q manual_calibrated=%t", view.ID, view.Name, source, cfg.AutoCapture.PlayerLocal.Calibrated)
		return cfg, nil
	}
	now := time.Now()
	snapshot := l.latestPlayerLocalBasisLocked(cfg, now)
	pose, err := l.freshPlayerLocalBasisLocked(cfg)
	if err != nil {
		appcore.AppendDiagnosticLog(logPath, "auto-capture move camera avatar_osc basis resolve error: view_id=%q view_name=%q status=%q fresh=%t raw=%d last=%q age_ms=%d err=%v", view.ID, view.Name, snapshot.Status, snapshot.Fresh, snapshot.RawSampleCount, snapshot.LastReceivedAddress, snapshot.AgeMS, err)
		return cfg, err
	}
	cfg.AutoCapture.PlayerLocal.BasisPose = pose
	cfg.AutoCapture.PlayerLocal.Calibrated = true
	if strings.TrimSpace(snapshot.UpdatedAt) != "" {
		cfg.AutoCapture.PlayerLocal.UpdatedAt = snapshot.UpdatedAt
	} else {
		cfg.AutoCapture.PlayerLocal.UpdatedAt = now.Format(time.RFC3339Nano)
	}
	appcore.AppendDiagnosticLog(logPath, "auto-capture move camera avatar_osc basis resolved: view_id=%q view_name=%q status=%q fresh=%t raw=%d last=%q age_ms=%d basis_pose=%+v local_pose=%+v", view.ID, view.Name, snapshot.Status, snapshot.Fresh, snapshot.RawSampleCount, snapshot.LastReceivedAddress, snapshot.AgeMS, pose, view.Pose)
	return cfg, nil
}

// 定期撮影で位置の変換が必要なのは、通常の基準でプレイヤー相対の構図を使うときだけ。
func needsAvatarBasis(cfg appcore.Config) bool {
	if cfg.ScheduledCollage == nil {
		return true
	}
	if normalizePlayerLocalBasisSource(cfg.AutoCapture.PlayerLocal.BasisSource) != appcore.PlayerLocalBasisSourceAvatarOSC {
		return false
	}
	opts := cfg.ScheduledSpout
	if opts == nil {
		return true // 順次撮影は PrepareCapture と同じ条件で待機する。
	}
	if opts.Mode != appcore.ScheduledSpoutDolly || opts.NativeLocal {
		return false
	}
	for _, view := range cfg.ScheduledDollyViews() {
		if view.CoordinateSpace == "player_local" {
			for _, panel := range cfg.ScheduledCollage.Panels {
				if panel.View == view.ID {
					return true
				}
			}
		}
	}
	return false
}

// WaitForCaptureReady は基準位置とワールドの情報が揃うまで待つ。
func (l *Link) WaitForCaptureReady(ctx context.Context, cfg appcore.Config, timeout time.Duration) error {
	cfg.Normalize()
	logPath := appcore.DiagnosticLogPath(l.configPath)
	if opts := cfg.ScheduledSpout; opts != nil && opts.Mode == appcore.ScheduledSpoutSenders {
		return ctx.Err() // 指定送信元の受信にはVRChatやOSCの準備は不要。
	}
	if !needsAvatarBasis(cfg) {
		if !cfg.AutoCapture.Presence.WatchOutputLog {
			return ctx.Err()
		}
		return waitForWorldStable(ctx, logPath, cfg, timeout, "multi_camera")
	}
	if cfg.ScheduledSpout == nil && cfg.AutoCapture.Capture.PreplacedLocalAnchorEnabled() {
		appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait: avatar_osc skipped preplaced_local_anchor=true")
		if !cfg.AutoCapture.Presence.WatchOutputLog {
			appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait complete: preplaced_local_anchor=true world_metadata=disabled")
			return nil
		}
		return waitForWorldStable(ctx, appcore.DiagnosticLogPath(l.configPath), cfg, timeout, "preplaced_local_anchor")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if cfg.AutoCapture.Capture.AutoEnablePreplaced {
		if fallbackAfter := avatarBeaconAutoFallbackAfter(cfg); fallbackAfter > timeout {
			timeout = fallbackAfter + time.Second
		}
	}
	pollInterval := 250 * time.Millisecond
	if timeout < pollInterval {
		pollInterval = timeout
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	var lastBasisStatus string
	var worldCandidate appcore.AutoCaptureVRChatMetadata
	var worldCandidateAt time.Time
	worldSeen := false
	worldStableDuration := 3 * time.Second
	basisReadySeen := false
	for {
		l.mu.Lock()
		snapshot := l.latestAvatarOSCBasisSnapshotLocked(cfg, time.Now())
		l.mu.Unlock()
		if snapshot.Status != lastBasisStatus {
			appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait: avatar_osc_status=%q fresh=%t auto_fallback=%t age_ms=%d error=%q", snapshot.Status, snapshot.Fresh, snapshot.AutoFallback, snapshot.AgeMS, snapshot.Error)
			lastBasisStatus = snapshot.Status
		}
		fallbackAfter := avatarBeaconAutoFallbackAfter(cfg)
		if snapshot.AutoFallback && cfg.AutoCapture.Capture.AutoEnablePreplaced {
			appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait: avatar_osc auto fallback enabled age_ms=%d threshold_ms=%d", snapshot.AgeMS, fallbackAfter.Milliseconds())
			if !cfg.AutoCapture.Presence.WatchOutputLog {
				appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait complete: auto_fallback=true world_metadata=disabled")
				return nil
			}
			return waitForWorldStable(ctx, appcore.DiagnosticLogPath(l.configPath), cfg, timeout, "avatar_osc_auto_fallback")
		}
		if snapshot.Status == "ready" && snapshot.Fresh {
			basisReadySeen = true
			if !cfg.AutoCapture.Presence.WatchOutputLog {
				appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait complete: avatar_osc_ready=true world_metadata=disabled")
				return nil
			}
			world := appcore.SnapshotVRChatWorld(cfg.AutoCapture.Presence.OutputLogDirectory)
			if world.WorldID == "" && world.InstanceID == "" {
				if !worldSeen {
					appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait: avatar_osc_ready=true world_metadata=unavailable")
				}
				worldSeen = true
				worldCandidate = appcore.AutoCaptureVRChatMetadata{}
				worldCandidateAt = time.Time{}
			} else if !worldSeen || world.WorldID != worldCandidate.WorldID || world.InstanceID != worldCandidate.InstanceID {
				worldCandidate = world
				worldCandidateAt = time.Now()
				worldSeen = true
				logWorldID, logInstanceID := worldMetadataLogFields(world)
				appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait: world_metadata candidate world_id=%q instance_id=%q stable_for_ms=0", logWorldID, logInstanceID)
			} else if time.Since(worldCandidateAt) >= worldStableDuration {
				logWorldID, logInstanceID := worldMetadataLogFields(world)
				appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait complete: avatar_osc_ready=true world_metadata_stable=true world_id=%q instance_id=%q stable_for_ms=%d", logWorldID, logInstanceID, time.Since(worldCandidateAt).Milliseconds())
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			if !basisReadySeen {
				return fmt.Errorf("AvatarBeacon basisがreadyにならず、開始時撮影を待機し続けました")
			}
			if cfg.AutoCapture.Presence.WatchOutputLog {
				return fmt.Errorf("VRChat output_logから現在world情報を取得または安定確認できず、開始時撮影を待機し続けました")
			}
			return fmt.Errorf("開始時撮影の準備完了を待機し続けました")
		case <-ticker.C:
		}
	}
}

func waitForWorldStable(ctx context.Context, logPath string, cfg appcore.Config, timeout time.Duration, reason string) error {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	pollInterval := 250 * time.Millisecond
	if timeout < pollInterval {
		pollInterval = timeout
	}
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	var candidate appcore.AutoCaptureVRChatMetadata
	var candidateAt time.Time
	stableDuration := 3 * time.Second
	for {
		world := appcore.SnapshotVRChatWorld(cfg.AutoCapture.Presence.OutputLogDirectory)
		if world.WorldID == "" && world.InstanceID == "" {
			candidate = appcore.AutoCaptureVRChatMetadata{}
			candidateAt = time.Time{}
			appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait: reason=%q world_metadata=unavailable", reason)
		} else if world.WorldID != candidate.WorldID || world.InstanceID != candidate.InstanceID {
			candidate = world
			candidateAt = time.Now()
			logWorldID, logInstanceID := worldMetadataLogFields(world)
			appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait: reason=%q world_metadata candidate world_id=%q instance_id=%q stable_for_ms=0", reason, logWorldID, logInstanceID)
		} else if time.Since(candidateAt) >= stableDuration {
			logWorldID, logInstanceID := worldMetadataLogFields(world)
			appcore.AppendDiagnosticLog(logPath, "auto-capture scheduler wait complete: reason=%q world_metadata_stable=true world_id=%q instance_id=%q stable_for_ms=%d", reason, logWorldID, logInstanceID, time.Since(candidateAt).Milliseconds())
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("VRChat output_logから現在world情報を取得または安定確認できず、開始時撮影を待機し続けました")
		case <-ticker.C:
		}
	}
}

func worldMetadataLogFields(world appcore.AutoCaptureVRChatMetadata) (string, string) {
	instanceID := strings.TrimSpace(world.InstanceID)
	if instanceID != "" {
		instanceID = "<redacted-vrchat-instance-id>"
	}
	return world.WorldID, instanceID
}

func boolPtr(value bool) *bool {
	return &value
}
