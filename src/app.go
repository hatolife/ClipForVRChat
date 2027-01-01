package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

var (
	copySingleURLIfNeeded = appcore.CopySingleURLIfNeeded
	deleteDiscordMessage  = appcore.DeleteDiscordMessage
)

// App は画面から呼ばれる操作を受け、処理の呼び出しと画面の状態の更新を行う。
type App struct {
	// Dolly callbacks run on the OSC receive thread, independently of the GUI.
	dollyMu               sync.Mutex
	dollyExports          chan string
	streamParks           appcore.StreamParkArchive
	dollyLoop             collageLoop
	dollyPath             string
	dollyPair             preparedPair
	collageParked         atomic.Bool
	lastSpoutFrameMS      atomic.Int64
	collageInputs         collageInputCache
	stream                streamState
	autoCaptureRunMu      sync.Mutex
	autoCapturePending    int
	cameraOwner           cameraJobKind
	cameraReleased        chan struct{}
	ctx                   context.Context
	desktop               desktop
	configPath            string
	link                  *vrclink.Link
	photoSuppression      *appcore.PhotoSuppression
	state                 UIState
	autoCancel            context.CancelFunc
	photoWatcherCancel    context.CancelFunc
	photoWatcherKey       string
	photoBaseline         *appcore.PhotoBaseline
	reviewMu              sync.Mutex
	photoReview           photoReviewState
	watcherCtx            context.Context
	clock                 captureClock
	timers                [captureTimerCount]captureTimer
	autoCaptureLiveConfig *appcore.Config
	parkingHold           *parkingHold
	settingsDraftDirty    bool
	allowClose            bool
	mu                    sync.Mutex
}

func NewApp(configPath string, initial UIState) *App {
	a := &App{
		configPath:         configPath,
		state:              initial,
		settingsDraftDirty: initial.UnsavedSettingsDraft,
		photoSuppression:   &appcore.PhotoSuppression{LogPath: appcore.DiagnosticLogPath(configPath)},
	}
	a.link = vrclink.New(configPath, a.currentConfig, a.emitOSCLog)
	a.link.OnDolly(a.observeDolly)
	return a
}

func (a *App) currentConfig() appcore.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state.Config
}

func (a *App) emitOSCLog(send bool, entries []vrclink.LogEntry) {
	name := "osc-log:entries"
	if send {
		name = "osc-send-log:entries"
	}
	a.emit(name, entries)
}

type AppInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	GitHub  string `json:"github"`
}

func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ctx = ctx
	a.logLifecycleLocked("startup begin: mode=%q config_path=%q", a.state.Mode, a.configPath)
	a.link.StartTrace()
	a.logStartupLocked()
	a.link.Restart(a.ctx, a.state.Config)
	if a.state.Mode == ModeResults {
		a.restartAutoPhotoWatcher(a.state.Config)
	}
	a.logLifecycleLocked("startup complete: mode=%q auto_capture_osc=%t auto_photo=%t", a.state.Mode, a.link.Listening(), a.autoCancel != nil)
}

func (a *App) domReady(ctx context.Context) {
	if a.desktop != nil {
		a.desktop.FitInitialSize()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ctx = ctx
	a.logLifecycleLocked("dom_ready")
}

func (a *App) beforeClose(ctx context.Context) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ctx = ctx
	if a.settingsDraftDirty && !a.allowClose {
		a.logLifecycleLocked("before_close: pending unsaved settings; preventing close")
		a.emit("settings:close-requested", nil)
		return true
	}
	a.logLifecycleLocked("before_close: allowing close")
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.stopScheduledCamera()
	a.EndCollageLoop()
	a.StopCollageStream()
	a.ClearCollagePreview()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.link.Stop()
	a.link.StopTrace()
	a.link.FlushLogs()
	if err := appcore.CleanupEmbeddedSpoutHelperCache(); err != nil {
		a.logLifecycleLocked("spout helper cache cleanup failed: %v", err)
	} else {
		a.logLifecycleLocked("spout helper cache cleanup complete")
	}
	a.logLifecycleLocked("shutdown complete")
}

// 定期撮影を止めてから、退避と飛行解除のためにOSC受信とアプリを残す。
// 解放側も mu を取得するため、ロックを外してから待つ。画像の保存や投稿は待たない。
func (a *App) stopScheduledCamera() {
	a.mu.Lock()
	a.logLifecycleLocked("shutdown begin: auto_capture_osc=%t auto_photo=%t", a.link.Listening(), a.autoCancel != nil)
	if a.autoCancel != nil {
		a.autoCancel()
		a.autoCancel = nil
	}
	a.releaseParkingLocked("shutdown")
	var released <-chan struct{}
	if a.cameraOwner == cameraScheduledStream || a.cameraOwner == cameraScheduled {
		released = a.cameraReleased
	}
	a.mu.Unlock()
	if released != nil {
		select {
		case <-released:
		case <-time.After(5 * time.Second):
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "shutdown: timed out waiting for scheduled camera release")
		}
	}
}

func (a *App) GetInitialState() UIState {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logLifecycleLocked("api GetInitialState begin")
	a.refreshHistory()
	a.logLifecycleLocked(
		"api GetInitialState complete: mode=%q results=%d history=%d message=%q",
		a.state.Mode,
		len(a.state.Results),
		len(a.state.History),
		a.state.Message,
	)
	return a.state
}

func (a *App) GetAppInfo() AppInfo {
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "ui lifecycle api GetAppInfo")
	return AppInfo{
		Name:    "ClipForVRChat",
		Version: appVersion(),
		GitHub:  githubURL,
	}
}

func (a *App) LogUserAction(action string, detail string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logUserActionLocked(action, detail)
}

func (a *App) logUserActionLocked(action string, detail string) {
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "ui action=%q detail=%q", strings.TrimSpace(action), strings.TrimSpace(detail))
}

func (a *App) logLifecycleLocked(format string, args ...any) {
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "ui lifecycle "+format, args...)
}

func (a *App) CreateEncryptedDiagnosticPackage() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.link.FlushLogs()
	path, err := createEncryptedDiagnosticPackage(a.configPath, a.state.Config)
	if err != nil {
		a.logUserActionLocked("diagnostic_package_failed", err.Error())
		return "", err
	}
	a.logUserActionLocked("diagnostic_package_created", path)
	return path, nil
}

func (a *App) CheckForUpdate() (appcore.UpdateInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	return appcore.CheckLatestRelease(ctx, nil, appVersion(), appReleaseTime())
}

type OSSLicense struct {
	Name      string `json:"name"`
	License   string `json:"license"`
	Copyright string `json:"copyright"`
	URL       string `json:"url"`
	Text      string `json:"text,omitempty"`
	Group     string `json:"group,omitempty"`
}

func (a *App) GetOSSLicenses() []OSSLicense {
	return ossLicenses()
}

type StartupShortcutStatus struct {
	Supported               bool   `json:"supported"`
	Enabled                 bool   `json:"enabled"`
	ShortcutName            string `json:"shortcutName"`
	ShortcutPath            string `json:"shortcutPath,omitempty"`
	CurrentTarget           string `json:"currentTarget,omitempty"`
	CurrentExe              string `json:"currentExe,omitempty"`
	TargetMatchesCurrentExe bool   `json:"targetMatchesCurrentExe"`
	Error                   string `json:"error,omitempty"`
}

func (a *App) GetStartupShortcutStatus() StartupShortcutStatus {
	return startupShortcutStatus()
}

func (a *App) SetStartupShortcutEnabled(enabled bool) (StartupShortcutStatus, error) {
	status, err := setStartupShortcut(enabled)
	a.mu.Lock()
	if err != nil {
		a.logUserActionLocked("startup_shortcut_error", fmt.Sprintf("enabled=%t err=%v", enabled, err))
	} else {
		a.logUserActionLocked("startup_shortcut_set", fmt.Sprintf("enabled=%t shortcut=%q target=%q", enabled, status.ShortcutPath, status.CurrentTarget))
	}
	a.mu.Unlock()
	return status, err
}
