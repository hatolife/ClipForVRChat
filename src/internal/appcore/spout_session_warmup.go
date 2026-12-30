package appcore

import (
	"errors"
	"fmt"
	"io"
)

var errSpoutSessionWarmupUnsupported = errors.New("Spout session helperはwarmupコマンドに対応していません")

type autoCaptureSpoutSessionWarmer interface {
	Warmup() (spoutCaptureSessionResponse, error)
}

func (session *spoutCaptureSession) Warmup() (spoutCaptureSessionResponse, error) {
	if session == nil || session.finished {
		return spoutCaptureSessionResponse{}, fmt.Errorf("Spout sessionは終了しています")
	}
	if _, err := io.WriteString(session.stdin, "warmup\n"); err != nil {
		session.Abort()
		return spoutCaptureSessionResponse{}, fmt.Errorf("Spout sessionへwarmup指示を送信できません: %w%s", err, session.stderrSuffix())
	}
	response, err := session.readResponse(session.ctx)
	if err != nil {
		session.Abort()
		return response, fmt.Errorf("Spout sessionのwarmup応答を受信できません: %w%s", err, session.stderrSuffix())
	}
	if response.Event == "command" && response.Code == "invalid_command" {
		diagAutoCapture(session.logPath, "spout session warmup unsupported: output_dir=%q", session.outputDir)
		return response, errSpoutSessionWarmupUnsupported
	}
	if response.Event != "warmed" {
		session.Abort()
		return response, fmt.Errorf("Spout sessionのwarmup応答種別が不正です: %q%s", response.Event, session.stderrSuffix())
	}
	if !response.OK {
		diagAutoCapture(session.logPath, "spout session warmup rejected: code=%q message=%q sender=%q frame=%d", response.Code, response.Message, response.SenderName, response.Frame)
		return response, fmt.Errorf("Spout warmupに失敗しました: %s", spoutCaptureSessionMessage(response))
	}
	diagAutoCapture(session.logPath, "spout session warmed: sender=%q width=%d height=%d frame=%d captured_at=%q", response.SenderName, response.Width, response.Height, response.Frame, response.CapturedAt)
	return response, nil
}
