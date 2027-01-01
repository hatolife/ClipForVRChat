package appcore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var autoCaptureStartSpoutSession = func(ctx context.Context, cfg AutoCaptureStreamConfig, outputDir, logPath string) (autoCaptureSpoutSession, error) {
	session, err := startSpoutCaptureSession(ctx, cfg, outputDir, logPath)
	if err != nil {
		return nil, err
	}
	return session, nil
}
var autoCaptureSpoutFrame = captureStreamFrameWithSpout

type autoCaptureSpoutSession interface {
	Capture() (spoutCaptureSessionResponse, error)
	Finish() (map[int]SpoutCaptureResult, error)
	Abort()
}

func (r *AutoCaptureRunner) applyCameraViewAndOptionsForShot(client oscClient, batchID string, shotID string, view CameraViewConfig) error {
	logPath := r.Config.DiagnosticLogPath
	started := time.Now()
	diagAutoCapture(logPath, "camera move begin: batch_id=%q shot_id=%q view_id=%q coordinate_space=%q", batchID, shotID, view.ID, view.CoordinateSpace)
	err := r.applyCameraViewAndOptions(client, view)
	status := "success"
	if err != nil {
		status = "error"
	}
	diagAutoCapture(logPath, "camera move end: batch_id=%q shot_id=%q view_id=%q status=%q duration_ms=%d err=%v", batchID, shotID, view.ID, status, time.Since(started).Milliseconds(), err)
	return err
}

type pendingSpoutSessionShot struct {
	shotID        string
	view          CameraViewConfig
	name          string
	outputPath    string
	capturePath   string
	sessionIndex  int
	primarySender bool
	sameAsFirst   bool
	stableLayout  bool
	wideFromFirst bool
	streamInfo    SpoutCaptureResult
	outputConfig  AutoCaptureConfig
	captureErr    error
}

func (r *AutoCaptureRunner) captureStreamBatchWithSession(ctx context.Context, client oscClient, batchID string, views []CameraViewConfig, sidecarUsers []PresenceUser, discordUsers []PresenceUser, confidence string, world AutoCaptureVRChatMetadata) (results []Result, err error) {
	cfg := r.Config.AutoCapture
	logPath := r.Config.DiagnosticLogPath
	started := time.Now()
	mode := "session"
	diagAutoCapture(logPath, "spout session pipeline begin: batch_id=%q views=%d", batchID, len(views))
	defer func() {
		diagAutoCapture(logPath, "spout session pipeline end: batch_id=%q mode=%q duration_ms=%d results=%d err=%v", batchID, mode, time.Since(started).Milliseconds(), len(results), err)
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.Output.Directory, 0755); err != nil {
		return nil, fmt.Errorf("Spout session出力フォルダを作成できません: %w", err)
	}
	sessionDir, err := os.MkdirTemp("", "clipforvrchat-spout-session-")
	if err != nil {
		return nil, fmt.Errorf("Spout session一時フォルダを作成できません: %w", err)
	}
	defer os.RemoveAll(sessionDir)

	// 復旧途中のキャンセルでも、撮影のために変更した状態を解除する。
	cameraFinished := false
	finishCamera := func() {
		if cameraFinished {
			return
		}
		if r.preserveSpout() {
			diagAutoCapture(logPath, "spout batch stream retained: scheduled=%t", cfg.Schedule.Enabled)
		} else if !cfg.Capture.PreplacedLocalAnchorEnabled() {
			if stopErr := sendCameraBoolCompat(client, logPath, "/usercamera/Streaming", false, "spout_batch_capture_complete"); stopErr != nil {
				diagAutoCapture(logPath, "spout batch stream stop error: err=%v", stopErr)
			}
		}
		r.keepCameraFlying = false
		if flyingErr := r.sendUserCameraFlying(client, "batch", false, "spout_batch_capture_complete"); flyingErr != nil {
			diagAutoCapture(logPath, "spout batch flying disable error: err=%v", flyingErr)
		}
		if lockErr := r.sendUserCameraLock(client, "batch", false, "spout_batch_capture_complete"); lockErr != nil {
			diagAutoCapture(logPath, "spout batch lock disable error: err=%v", lockErr)
		}
		cameraFinished = true
		r.finishUserCameraStateOnce(client, batchID)
	}
	defer finishCamera()
	prepareStarted := time.Now()
	diagAutoCapture(logPath, "spout batch sender prepare begin: batch_id=%q", batchID)
	prepareErr := r.recoverEmptySpoutSenderList(ctx, client, "batch")
	diagAutoCapture(logPath, "spout batch sender prepare end: batch_id=%q duration_ms=%d err=%v", batchID, time.Since(prepareStarted).Milliseconds(), prepareErr)
	if prepareErr != nil {
		return nil, prepareErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sessionStarted := time.Now()
	diagAutoCapture(logPath, "spout batch session start begin: batch_id=%q", batchID)
	session, startErr := autoCaptureStartSpoutSession(ctx, cfg.Stream, sessionDir, logPath)
	diagAutoCapture(logPath, "spout batch session start end: batch_id=%q duration_ms=%d err=%v", batchID, time.Since(sessionStarted).Milliseconds(), startErr)
	if startErr != nil {
		if r.RequireSession {
			return nil, startErr
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		session = nil
		mode = "one_shot"
		diagAutoCapture(logPath, "spout batch fallback: batch_id=%q reason=%q elapsed_ms=%d sender_prepare_repeated=false", batchID, startErr.Error(), time.Since(started).Milliseconds())
	}
	finished := false
	defer func() {
		if session != nil && !finished {
			session.Abort()
		}
	}()

	if !cfg.Capture.PreplacedLocalAnchorEnabled() {
		if err := r.prepareSpoutSessionCameraMotion(client); err != nil {
			return nil, err
		}
		r.keepCameraFlying = true
		if err := r.sendUserCameraFlying(client, "batch", true, "spout_session_begin"); err != nil {
			return nil, err
		}
	}
	windowStarted := time.Now()
	diagAutoCapture(logPath, "spout batch capture window begin: batch_id=%q mode=%q", batchID, mode)
	pending := make([]pendingSpoutSessionShot, 0, len(views))
	tracking := cfg.Restore.Snapshot.LookAtMe != nil && *cfg.Restore.Snapshot.LookAtMe
	var previous *SpoutFrameStats
	var firstMove cameraMove
	var separated, wide, arrived, missed bool
	for i, view := range views {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		shotID := fmt.Sprintf("%s-%02d", batchID, i+1)
		name := view.Name
		if name == "" {
			name = view.ID
		}
		item := pendingSpoutSessionShot{shotID: shotID, view: view, name: name}
		shotStarted := time.Now()
		diagAutoCapture(logPath, "spout session shot begin: batch_id=%q shot_id=%q index=%d view_id=%q", batchID, shotID, i+1, view.ID)
		if err := r.applyCameraViewAndOptionsForShot(client, batchID, shotID, view); err != nil {
			item.captureErr = err
			pending = append(pending, item)
			diagAutoCapture(logPath, "spout session shot failed: shot_id=%q view_id=%q stage=%q duration_ms=%d err=%v", shotID, view.ID, "pose", time.Since(shotStarted).Milliseconds(), err)
			continue
		}
		poseElapsed := time.Since(shotStarted)
		settle := time.Duration(cfg.Capture.SettleDelayMS) * time.Millisecond
		if view.SettleDelayMS > 0 {
			settle = time.Duration(view.SettleDelayMS) * time.Millisecond
		}
		waitStarted := time.Now()
		diagAutoCapture(logPath, "shot wait begin: batch_id=%q shot_id=%q view_id=%q settle_ms=%d capture_delay_ms=%d", batchID, shotID, view.ID, settle.Milliseconds(), view.CaptureDelayMS)
		if !sleepContext(ctx, settle) || !r.waitCaptureDelay(ctx, view, name) {
			return nil, ctx.Err()
		}
		// Unspecified options keep the state set by the preceding view.
		if view.LookAtMe != nil {
			tracking = *view.LookAtMe
		}
		if err := r.settleStreamView(ctx, client, session, &view, settle, tracking, previous); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			item.captureErr = err
			diagAutoCapture(logPath, "tracking position failed: view_id=%q err=%v", view.ID, err)
			// A measured miss has no frame. Keep its requested view and plan an
			// output slot only when a previously parked route could be available.
			if _, offTarget := err.(trackingPositionError); !offTarget || session == nil || r.CollageParkingPose == nil || r.StreamRecovery == nil {
				pending = append(pending, item)
				continue
			}
		}
		// Keep the actual view and its post-correction basis for this shot.
		item.view, item.outputConfig = view, r.Config.AutoCapture
		if firstMove.sent.IsZero() {
			firstMove = r.lastMove
		} else {
			distance := cameraDistance(firstMove.pose.Position, r.lastMove.pose.Position)
			separated = separated || distance >= .5
			item.wideFromFirst = distance >= 1
			wide = wide || item.wideFromFirst
		}
		waitElapsed := time.Since(waitStarted)
		diagAutoCapture(logPath, "shot wait end: batch_id=%q shot_id=%q view_id=%q duration_ms=%d", batchID, shotID, view.ID, waitElapsed.Milliseconds())
		item.outputPath, err = r.streamOutputPath(batchID, shotID, i+1, view)
		if err != nil {
			item.captureErr = err
			pending = append(pending, item)
			continue
		}
		r.reserveSourcePath(item.outputPath)
		item.capturePath = item.outputPath
		if strings.EqualFold(filepath.Ext(item.outputPath), ".jpg") || strings.EqualFold(filepath.Ext(item.outputPath), ".jpeg") {
			item.capturePath = filepath.Join(sessionDir, fmt.Sprintf("converted-%06d.png", i+1))
		}
		if item.captureErr != nil {
			pending = append(pending, item)
			continue
		}
		captureStarted := time.Now()
		diagAutoCapture(logPath, "spout session capture begin: batch_id=%q shot_id=%q view_id=%q", batchID, shotID, view.ID)
		var response spoutCaptureSessionResponse
		var captureErr error
		if session != nil {
			response, captureErr = session.Capture()
			previous = unnumberedStreamStats(response)
			if tracking && captureErr == nil && response.FrameStats != nil {
				diagAutoCapture(logPath, "tracking result: view_id=%q mean=%.3f near_black=%.3f", view.ID, response.FrameStats.Mean, response.FrameStats.NearBlackRatio)
			}
		} else {
			// one-shotのPNG生成は撮影中に必要だが、画像確定と投稿は後で行う。
			item.capturePath = filepath.Join(sessionDir, fmt.Sprintf("fallback-%06d.png", i+1))
			item.streamInfo, captureErr = autoCaptureSpoutFrame(ctx, cfg.Stream, item.capturePath, logPath)
			response.OK = captureErr == nil
		}

		captureElapsed := time.Since(captureStarted)
		if captureErr == nil && response.OK && r.OnSpoutFrame != nil {
			r.OnSpoutFrame()
		}
		item.sessionIndex = response.Index
		item.primarySender = strings.EqualFold(response.SenderName, "VRCSender1")
		item.sameAsFirst = response.SameAsFirst
		item.stableLayout = response.StableLayout
		// A late pose unrelated to the last command can arrive even when the
		// camera follows the player. Only compare with that command's target.
		if session != nil && r.StreamRecovery != nil && !cfg.Capture.PreplacedLocalAnchorEnabled() {
			if pos, ok := r.Feedback.positionAfter(r.lastMove); ok {
				gap := cameraDistance(pos, r.lastMove.pose.Position)
				arrived = arrived || gap <= .25
				missed = missed || gap > .5
			}
		}
		item.captureErr = captureErr
		pending = append(pending, item)
		diagAutoCapture(logPath, "spout session capture end: batch_id=%q shot_id=%q view_id=%q session_index=%d ok=%t pose_ms=%d configured_settle_ms=%d configured_capture_delay_ms=%d wait_ms=%d frame_wait_ms=%d total_ms=%d err=%v", batchID, shotID, view.ID, response.Index, response.OK, poseElapsed.Milliseconds(), settle.Milliseconds(), view.CaptureDelayMS, waitElapsed.Milliseconds(), captureElapsed.Milliseconds(), time.Since(shotStarted).Milliseconds(), captureErr)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Sample the last position before restoration or another job can move
	// the camera. Compare images during the existing output validation.
	var comparison *streamViewComparison
	if session != nil && separated && r.Feedback.Pose != nil && !cfg.Capture.PreplacedLocalAnchorEnabled() {
		_, observed := r.Feedback.positionAfter(firstMove)
		// A looser image match needs more evidence than an almost exact repeat.
		// Any confirmed arrival or ambiguous late position vetoes that fallback.
		allowLayout := wide && len(pending) >= 3 && !arrived && (!observed || missed)
		if reason := r.streamRetryReason(pending, observed, allowLayout); reason != "" {
			diagAutoCapture(logPath, "stream recovery begin: views=%d reason=%s position_feedback=%t target_missed=%t stable_layout_allowed=%t", len(pending), reason, observed, missed, allowLayout)
			r.KeepStreaming = true
			session.Abort()
			session, err = autoCaptureStartSpoutSession(ctx, cfg.Stream, sessionDir, logPath)
			if err != nil {
				return nil, err
			}
			if err = r.recaptureStream(ctx, client, sessionDir, session, pending, allowLayout); err != nil {
				diagAutoCapture(logPath, "stream recovery failed: err=%v", err)
				return nil, err
			}
			if r.StreamRecovery.OnRecovered != nil {
				r.StreamRecovery.OnRecovered()
			}
		} else if !observed && r.OnUnchangedViews != nil {
			comparison = &streamViewComparison{}
		}
	}
	windowElapsed := time.Since(windowStarted)
	diagAutoCapture(logPath, "spout batch capture window complete: batch_id=%q mode=%q views=%d duration_ms=%d", batchID, mode, len(views), windowElapsed.Milliseconds())
	finishCamera()
	if r.OnCameraReleased != nil {
		r.OnCameraReleased()
	}

	postprocessStarted := time.Now()
	diagAutoCapture(logPath, "spout batch postprocess begin: batch_id=%q mode=%q", batchID, mode)
	defer func() {
		diagAutoCapture(logPath, "spout batch postprocess end: batch_id=%q mode=%q duration_ms=%d", batchID, mode, time.Since(postprocessStarted).Milliseconds())
	}()
	var written map[int]SpoutCaptureResult
	var finishErr error
	if session != nil {
		finishStarted := time.Now()
		diagAutoCapture(logPath, "spout session finish begin: batch_id=%q requested=%d", batchID, len(pending))
		written, finishErr = session.Finish()
		diagAutoCapture(logPath, "spout session finish end: batch_id=%q duration_ms=%d written=%d err=%v", batchID, time.Since(finishStarted).Milliseconds(), len(written), finishErr)
		finished = true
	}
	results = make([]Result, 0, len(pending))
	for _, item := range pending {
		if err := ctx.Err(); err != nil {
			return results, err
		}
		imageStarted := time.Now()
		diagAutoCapture(logPath, "shot output begin: batch_id=%q shot_id=%q view_id=%q session_index=%d output=%q", batchID, item.shotID, item.view.ID, item.sessionIndex, item.outputPath)
		result := Result{Name: item.name}
		if item.captureErr != nil {
			result.Error = item.captureErr.Error()
		} else {
			installed := item.streamInfo
			if session != nil {
				if item.sessionIndex <= 0 {
					result.Error = "Spout sessionでフレーム要求を開始できませんでした。"
				} else if writeInfo, ok := written[item.sessionIndex]; !ok {
					if finishErr != nil {
						result.Error = finishErr.Error()
					} else {
						result.Error = "Spout sessionの画像出力結果がありません。"
					}
				} else {
					var installErr error
					installed, installErr = installSpoutSessionFrame(sessionDir, item.sessionIndex, writeInfo, item.capturePath, comparison)
					if installErr != nil {
						result.Error = installErr.Error()
					}
				}
			}
			if result.Error == "" && item.capturePath != item.outputPath {
				if convertErr := convertAutoCaptureImage(item.capturePath, item.outputPath, cfg.Output.ImageFormat); convertErr != nil {
					result.Error = convertErr.Error()
				} else {
					_ = os.Remove(item.capturePath)
				}
			}
			if result.Error == "" {
				outputRunner := *r
				outputRunner.Config.AutoCapture = item.outputConfig
				result = outputRunner.finalizeAutoCaptureImage(item.outputPath, batchID, item.shotID, item.view, sidecarUsers, discordUsers, confidence, world, installed)
			}
		}
		results = append(results, result)
		diagAutoCapture(logPath, "shot output end: batch_id=%q shot_id=%q view_id=%q duration_ms=%d source_path=%q error=%q", batchID, item.shotID, item.view.ID, time.Since(imageStarted).Milliseconds(), result.SourcePath, result.Error)
		if !result.SkippedSave {
			r.emit(AutoCaptureEvent{BatchID: batchID, ShotID: item.shotID, Path: result.SourcePath, Error: result.Error, Message: result.Name})
		}
	}
	if comparison.unchanged(len(views)) && finishErr == nil && ctx.Err() == nil {
		diagAutoCapture(logPath, "stream views nearly unchanged: views=%d position_feedback=false", len(views))
		r.OnUnchangedViews()
	}
	if finishErr != nil {
		diagAutoCapture(logPath, "spout session finish warning: err=%v", finishErr)
	}
	return results, nil
}

func (r AutoCaptureRunner) prepareSpoutSessionCameraMotion(client oscClient) error {
	logPath := r.Config.DiagnosticLogPath
	diagAutoCapture(logPath, "osc send begin: address=%q value=%t detail=%q", "/usercamera/SmoothMovement", false, "spout_session_begin")
	if err := client.sendBool("/usercamera/SmoothMovement", false); err != nil {
		diagAutoCapture(logPath, "osc send error: address=%q value=%t detail=%q err=%v", "/usercamera/SmoothMovement", false, "spout_session_begin", err)
		return err
	}
	diagAutoCapture(logPath, "osc send success: address=%q value=%t detail=%q", "/usercamera/SmoothMovement", false, "spout_session_begin")
	return nil
}
