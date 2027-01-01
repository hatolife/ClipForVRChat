package main

import (
	"fmt"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

// Protected by App.dollyMu, separate from App.mu used by OSC logging. A stop notification has no reason or path ID.
// Only replay near the end of the fixed shot we started, never on a timer.
type collageLoop struct {
	started time.Time
	cfg     appcore.AutoCaptureOSCConfig
	count   int
	status  string
}

func (l *collageLoop) observe(now time.Time, playing bool) {
	if l.started.IsZero() {
		return
	}
	elapsed := now.Sub(l.started)
	if playing && elapsed < 5*time.Second {
		l.started = now
		return
	}
	if !playing && elapsed < time.Second && l.count > 0 {
		// Ignore a duplicate stop from the previous cycle.
		return
	}
	l.started = time.Time{}
	if playing || elapsed < appcore.CollagePathDuration-time.Second || elapsed > appcore.CollagePathDuration+4*time.Second {
		l.status = "再生状態が変わったため自動ループを終了しました。"
		return
	}
	if err := appcore.SetCollagePlayback(l.cfg, true); err != nil {
		l.status = "再開できませんでした。OSC設定を確認してください。"
		return
	}
	l.count++
	l.started = now
	l.status = fmt.Sprintf("自動ループ 再生指示 %d回", l.count)
}

func (a *App) CollageLoopStatus() string {
	a.dollyMu.Lock()
	defer a.dollyMu.Unlock()
	if !a.dollyLoop.started.IsZero() && time.Since(a.dollyLoop.started) > appcore.CollagePathDuration+4*time.Second {
		a.dollyLoop = collageLoop{status: "終了通知なし。再生が止まる場合はOSC受信かVRChatの「繰り返す」を確認してください。"}
	}
	return a.dollyLoop.status
}

func (a *App) EndCollageLoop() {
	a.dollyMu.Lock()
	defer a.dollyMu.Unlock()
	a.dollyLoop = collageLoop{}
	a.dollyPath = ""
}

func (a *App) observeDolly(e vrclink.DollyEvent) bool {
	if e.ExportPath == "" {
		a.observeParkingPlayback(e)
	}
	a.dollyMu.Lock()
	defer a.dollyMu.Unlock()
	if e.ExportPath != "" {
		select {
		case a.dollyExports <- e.ExportPath:
			return true
		default:
			return false
		}
	}
	before := a.dollyLoop.count
	a.dollyLoop.observe(e.At, e.Playing)
	if !e.Playing && before == a.dollyLoop.count && a.dollyLoop.started.IsZero() {
		a.dollyPath = ""
	}
	return false
}

// The normal camera never interrupts an active loop or takes another
// request's export channel. The camera is reserved by the calling batch.
func (a *App) listenStreamExport() (<-chan string, func()) {
	a.dollyMu.Lock()
	defer a.dollyMu.Unlock()
	if a.dollyExports != nil || a.dollyPath != "" || !a.dollyLoop.started.IsZero() {
		return nil, nil
	}
	exports := make(chan string, 1)
	a.dollyExports = exports
	return exports, func() {
		a.dollyMu.Lock()
		defer a.dollyMu.Unlock()
		if a.dollyExports == exports {
			a.dollyExports = nil
		}
	}
}
