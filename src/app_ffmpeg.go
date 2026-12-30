package main

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

type FFmpegStatus struct {
	Available bool   `json:"available"`
	Path      string `json:"path"`
	Version   string `json:"version"`
	Message   string `json:"message"`
}

func (a *App) CheckFFmpeg(ffmpegPath string) FFmpegStatus {
	logPath := appcore.DiagnosticLogPath(a.configPath)
	resolved, err := appcore.ResolveFFmpegPath(ffmpegPath)
	if err != nil {
		appcore.AppendDiagnosticLog(logPath, "ffmpeg check missing: path=%q err=%v", ffmpegPath, err)
		return FFmpegStatus{
			Available: false,
			Message:   "ffmpegがインストールされていないかPATHにありません。Stream方式を使うにはffmpegをインストールするか、ffmpeg.exeのパスを指定してください。",
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, resolved, "-version") // #nosec G204 -- user-configured local ffmpeg path used for availability check.
	output, runErr := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		appcore.AppendDiagnosticLog(logPath, "ffmpeg check timeout: path=%q resolved=%q", ffmpegPath, resolved)
		return FFmpegStatus{Available: false, Path: resolved, Message: "ffmpeg -versionがタイムアウトしました。ffmpegパスを確認してください。"}
	}
	if runErr != nil {
		appcore.AppendDiagnosticLog(logPath, "ffmpeg check error: path=%q resolved=%q err=%v output=%q", ffmpegPath, resolved, runErr, strings.TrimSpace(string(output)))
		return FFmpegStatus{Available: false, Path: resolved, Message: "ffmpegは見つかりましたが実行できませんでした: " + runErr.Error()}
	}
	version := firstNonEmptyLine(string(output))
	appcore.AppendDiagnosticLog(logPath, "ffmpeg check success: path=%q resolved=%q version=%q", ffmpegPath, resolved, version)
	return FFmpegStatus{
		Available: true,
		Path:      resolved,
		Version:   version,
		Message:   "ffmpegを利用できます。",
	}
}

func (a *App) InstallFFmpegWithWinget() FFmpegStatus {
	logPath := appcore.DiagnosticLogPath(a.configPath)
	if _, err := exec.LookPath("winget"); err != nil {
		appcore.AppendDiagnosticLog(logPath, "ffmpeg install skipped: winget_missing err=%v", err)
		return FFmpegStatus{Available: false, Message: "wingetが見つかりません。Microsoft Storeのアプリ インストーラーを更新するか、手動でffmpegをインストールしてください。"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	appcore.AppendDiagnosticLog(logPath, "ffmpeg install begin: command=%q", "winget install ffmpeg")
	cmd := exec.CommandContext(ctx, "winget", "install", "ffmpeg") // #nosec G204 -- fixed installer command requested by user.
	output, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(output))
	if len(trimmed) > 1000 {
		trimmed = trimmed[len(trimmed)-1000:]
	}
	if ctx.Err() == context.DeadlineExceeded {
		appcore.AppendDiagnosticLog(logPath, "ffmpeg install timeout: output=%q", trimmed)
		return FFmpegStatus{Available: false, Message: "winget install ffmpegがタイムアウトしました。PowerShellで同じコマンドを確認してください。"}
	}
	if err != nil {
		appcore.AppendDiagnosticLog(logPath, "ffmpeg install error: err=%v output=%q", err, trimmed)
		return FFmpegStatus{Available: false, Message: "winget install ffmpegに失敗しました: " + err.Error() + installOutputSuffix(trimmed)}
	}
	appcore.AppendDiagnosticLog(logPath, "ffmpeg install success: output=%q", trimmed)
	status := a.CheckFFmpeg("ffmpeg")
	if status.Available {
		status.Message = "ffmpegをインストールし、利用可能なことを確認しました。"
		return status
	}
	status.Message = "winget install ffmpegは完了しましたが、現在のアプリからffmpegを見つけられません。アプリを再起動するか、ffmpeg.exeのパスを指定してください。"
	return status
}

func firstNonEmptyLine(value string) string {
	for _, line := range strings.Split(value, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return ""
}

func installOutputSuffix(output string) string {
	output = strings.TrimSpace(output)
	if output == "" {
		return ""
	}
	return " / " + output
}
