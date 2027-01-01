package main

import (
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

// ConnectionStatus はVRChat、このアプリ、転送先のつながりを画面へ渡す。
type ConnectionStatus struct {
	Receiving       bool                        `json:"receiving"`
	LastReceivedMS  int64                       `json:"lastReceivedMs"`
	ListenPort      int                         `json:"listenPort"`
	Listening       bool                        `json:"listening"`
	SendPort        int                         `json:"sendPort"`
	CameraMode      *int                        `json:"cameraMode,omitempty"`
	CameraStreaming *bool                       `json:"cameraStreaming,omitempty"`
	SpoutFrameAgeMS *int64                      `json:"spoutFrameAgeMs,omitempty"`
	Beacon          vrclink.PlayerBasisSnapshot `json:"beacon"`
}

func (a *App) GetAvatarBeaconOSCExcludeRegex() string {
	a.mu.Lock()
	cfg := a.state.Config
	cfg.Normalize()
	pattern := vrclink.AddressFilterPattern(cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix)
	a.mu.Unlock()
	return "^(?!.*(?:" + pattern + ")(?:\\s|\\||$)).*$"
}

func (a *App) GetAvatarBeaconOSCIncludeRegex() string {
	a.mu.Lock()
	cfg := a.state.Config
	cfg.Normalize()
	pattern := vrclink.AddressFilterPattern(cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix)
	a.mu.Unlock()
	return "(?:" + pattern + ")(?:\\s|\\||$)"
}

func (a *App) GetLatestCameraPose() appcore.CameraPoseSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.link.CameraPose(a.state.Config)
}

func (a *App) GetLatestPlayerLocalBasis() vrclink.PlayerBasisSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.link.PlayerBasis(a.state.Config, time.Now())
}

func (a *App) GetAvatarOSCBasisStatus() vrclink.PlayerBasisSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.link.AvatarBasis(a.state.Config, time.Now())
}

func (a *App) GetOSCLogEntries() []vrclink.LogEntry { return a.link.ReceiveLog() }

func (a *App) GetOSCSendLogEntries() []vrclink.LogEntry { return a.link.SendLog() }

func (a *App) SendDebugOSC(line string) (appcore.DebugOSCSendResult, error) {
	a.mu.Lock()
	cfg := a.state.Config
	cfg.Normalize()
	a.logUserActionLocked("debug_osc_send", strings.TrimSpace(line))
	a.mu.Unlock()
	return a.link.SendDebug(cfg, line)
}

// noteSpoutFrame は実際の受信に成功した場合だけ呼ぶ。送信元の列挙や保存画像の再描画では更新しない。
func (a *App) noteSpoutFrame() { a.lastSpoutFrameMS.Store(time.Now().UnixMilli()) }

// RecheckAvatarBeacon runs only for the connection screen's manual check.
func (a *App) RecheckAvatarBeacon() {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	a.link.RecheckAvatarBeacon(ctx)
}

func (a *App) GetConnectionStatus() ConnectionStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	cfg := a.state.Config
	cfg.Normalize()
	status := ConnectionStatus{
		LastReceivedMS: -1,
		ListenPort:     cfg.AutoCapture.OSC.ReceivePort,
		Listening:      a.link.Listening(),
		SendPort:       cfg.AutoCapture.OSC.SendPort,
		Beacon:         a.link.AvatarBasis(cfg, now),
	}
	status.CameraMode, status.CameraStreaming = a.link.CameraStatus(now)
	if at := a.lastSpoutFrameMS.Load(); at > 0 {
		if age := now.UnixMilli() - at; age >= 0 && age < vrclink.ConnectionFreshness.Milliseconds() {
			status.SpoutFrameAgeMS = &age
		}
	}
	if receivedAt := a.link.LastReceivedAt(); !receivedAt.IsZero() {
		status.LastReceivedMS = now.Sub(receivedAt).Milliseconds()
		status.Receiving = status.LastReceivedMS < vrclink.ConnectionFreshness.Milliseconds()
	}
	return status
}
