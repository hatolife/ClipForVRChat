// Package vrclink はVRChatとのOSCのやりとりと、そこから分かるカメラとアバターの位置を扱う。
// 画面の実装には依存しない。
package vrclink

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

// Link はOSCの受信、転送、記録と、受信した値の保持をまとめる。
type Link struct {
	configPath string
	config     func() appcore.Config // 受信処理が参照する最新の設定。muを持たずに呼ぶ。
	log        *messageLog

	mu                    sync.Mutex
	cancel                context.CancelFunc
	receiverHost          string
	receiverPort          int
	receiverLogPath       string
	receiverForwardKey    string
	receiverSeq           uint64
	receiverDone          chan struct{}
	latestPose            appcore.CameraPoseConfig
	poseAt                time.Time
	userCameraSamples     map[string]CameraSample
	cameraSequence        uint64
	dollyHandler          func(DollyEvent) bool
	lastDollyPlay         DollyEvent
	previousDollyPlay     DollyEvent
	latestAvatarOSCBasis  avatarOSCBasisState
	avatarBeaconVersion   string
	avatarOSCContext      avatarBasisContext
	avatarCache           avatarBasisCache
	avatarWorldLog        appcore.VRChatWorldCache
	avatarOSCContextAt    time.Time
	avatarOSCBasisSamples map[string]avatarOSCBasisSample
	traceCleanup          func()
}

// New は停止した状態のLinkを作る。onLogは記録が増えたときに、間隔を空けて呼ばれる。
func New(configPath string, config func() appcore.Config, onLog func(send bool, entries []LogEntry)) *Link {
	l := &Link{configPath: configPath, config: config, log: newMessageLog(configPath, onLog)}
	l.loadAvatarCache()
	return l
}

// Listening は受信処理が動いているかを返す。
func (l *Link) Listening() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cancel != nil
}

// LastReceivedAt は最後に正しいOSCを受信した時刻を返す。
func (l *Link) LastReceivedAt() time.Time { return l.log.lastReceived() }

// ReceiveLog は受信と転送の記録を返す。
func (l *Link) ReceiveLog() []LogEntry { return l.log.entries(false) }

// SendLog は送信の記録を返す。
func (l *Link) SendLog() []LogEntry { return l.log.entries(true) }

// FlushLogs は記録をファイルへ書き出す。
func (l *Link) FlushLogs() { l.log.flush() }

// StartTrace はこのアプリが送ったOSCの記録を始める。
func (l *Link) StartTrace() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.traceCleanup != nil {
		return
	}
	l.traceCleanup = appcore.SetOSCTraceHandler(func(event appcore.OSCTraceEvent) {
		l.log.record(LogEntry{
			Direction: event.Direction,
			Address:   event.Address,
			TypeTags:  event.TypeTags,
			Values:    formatOSCLogValues(event.TypeTags, event.Payload),
			Target:    event.Target,
			Status:    event.Status,
			Error:     event.Error,
		})
	})
}

// StopTrace は送ったOSCの記録を止める。
func (l *Link) StopTrace() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.traceCleanup == nil {
		return
	}
	l.traceCleanup()
	l.traceCleanup = nil
}

// SendDebug は1行で書かれたOSCを送り、送信の記録へ残す。
func (l *Link) SendDebug(cfg appcore.Config, line string) (appcore.DebugOSCSendResult, error) {
	logPath := appcore.DiagnosticLogPath(l.configPath)
	beforeSeq := l.log.lastSendSeq()
	result, err := appcore.SendDebugOSCLine(cfg.AutoCapture.OSC, line)
	l.log.recordDebugResult(beforeSeq, result, err)
	if err != nil {
		appcore.AppendDiagnosticLog(logPath, "debug osc send failed: target=%q address=%q types=%q err=%v", result.Target, result.Address, result.TypeTags, err)
		return result, err
	}
	appcore.AppendDiagnosticLog(logPath, "debug osc send success: target=%q address=%q types=%q", result.Target, result.Address, result.TypeTags)
	return result, nil
}

// ConnectionFreshness は接続画面で現在の信号として扱う期間。復元用の保存期間とは独立している。
const ConnectionFreshness = 15 * time.Second

// CameraStatus はVRChatのカメラモードと配信状態を個別に判定する。
// /usercamera/Mode が0でも /usercamera/Streaming がオンのことがある。
func (l *Link) CameraStatus(now time.Time) (mode *int, streaming *bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.userCameraSamples["/usercamera/Mode"]; s.HasInt && now.Sub(s.ReceivedAt) < ConnectionFreshness {
		mode = &s.Int
	}
	if s := l.userCameraSamples["/usercamera/Streaming"]; s.HasBool && now.Sub(s.ReceivedAt) < ConnectionFreshness {
		streaming = &s.Bool
	}
	return
}

// CameraPose は最後に受信したカメラの位置を返す。
func (l *Link) CameraPose(cfg appcore.Config) appcore.CameraPoseSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.latestCameraPoseLocked(cfg)
}

// CameraShot は構図として保存できる、いまのカメラの位置と設定を表す。
type CameraShot struct {
	Pose     appcore.CameraPoseConfig
	Zoom     *float64
	Exposure *float64
}

// FreshCameraShot はいまのカメラの位置と設定を返す。位置が古い場合はエラーを返す。
func (l *Link) FreshCameraShot(cfg appcore.Config) (CameraShot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	pose, err := l.freshCameraPoseLocked(cfg)
	if err != nil {
		return CameraShot{}, err
	}
	state := l.latestUserCameraStateLocked(cfg, time.Now())
	return CameraShot{Pose: pose, Zoom: state.Zoom, Exposure: state.Exposure}, nil
}

// PlayerBasis は設定で選ばれた取得元の、プレイヤーの基準位置を返す。
func (l *Link) PlayerBasis(cfg appcore.Config, now time.Time) PlayerBasisSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.latestPlayerLocalBasisLocked(cfg, now)
}

// AvatarBasis は取得元の設定に関わらず、AvatarBeaconから分かる基準位置を返す。
func (l *Link) AvatarBasis(cfg appcore.Config, now time.Time) PlayerBasisSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.latestAvatarOSCBasisSnapshotLocked(cfg, now)
}

// FreshPlayerBasis は撮影に使える基準位置を返す。使えない場合は理由をエラーで返す。
func (l *Link) FreshPlayerBasis(cfg appcore.Config) (appcore.CameraPoseConfig, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.latestPlayerLocalBasisLocked(cfg, time.Now()).capturePose()
}

// BasisRefresher は撮影の途中で基準位置を取り直す関数を返す。
func (l *Link) BasisRefresher(cfg appcore.Config) func() (appcore.CameraPoseConfig, string, error) {
	return func() (appcore.CameraPoseConfig, string, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		snapshot := l.latestPlayerLocalBasisLocked(cfg, time.Now())
		pose, err := snapshot.capturePose()
		if err != nil {
			return appcore.CameraPoseConfig{}, "", err
		}
		return pose, snapshot.UpdatedAt, nil
	}
}

// AddressFilterPattern はAvatarBeaconが使うアドレスに一致する正規表現を返す。
func AddressFilterPattern(prefix string) string { return avatarBeaconOSCAddressFilterPattern(prefix) }

func normalizePlayerLocalBasisSource(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "avatar_osc":
		return "avatar_osc"
	default:
		return "manual"
	}
}
