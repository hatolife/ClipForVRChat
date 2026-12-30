package main

import (
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

// ConnectionStatus はVRChat、このアプリ、転送先のつながりを画面へ渡す。
type ConnectionStatus struct {
	Receiving      bool                        `json:"receiving"`
	LastReceivedMS int64                       `json:"lastReceivedMs"`
	ListenPort     int                         `json:"listenPort"`
	Listening      bool                        `json:"listening"`
	SendPort       int                         `json:"sendPort"`
	CameraMode     *int                        `json:"cameraMode,omitempty"`
	Beacon         vrclink.PlayerBasisSnapshot `json:"beacon"`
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
		CameraMode:     a.link.CameraMode(),
		Beacon:         a.link.AvatarBasis(cfg, now),
	}
	if receivedAt := a.link.LastReceivedAt(); !receivedAt.IsZero() {
		status.LastReceivedMS = now.Sub(receivedAt).Milliseconds()
		status.Receiving = status.LastReceivedMS < 15000
	}
	return status
}
