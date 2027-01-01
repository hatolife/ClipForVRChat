package main

import (
	"context"
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

// runScheduledSpout はタイマーが取得済みのカメラを使う。手動撮影のプレビューや出力設定には触れない。
func (a *App) runScheduledSpout(ctx context.Context, cfg appcore.Config, release func(), comparison *appcore.CaptureComparison) ([]appcore.Result, string, error) {
	var frame CollageFrame
	if err := ctx.Err(); err != nil {
		return nil, frame.parkingNotice, err
	}
	opts := cfg.ScheduledSpout
	if cfg.ScheduledCollage == nil || opts == nil {
		return nil, "", fmt.Errorf("マルチカメラの定期撮影を設定してください")
	}
	layout := *cfg.ScheduledCollage
	// Dollyの受信時には送信元名を書き込む。次の撮影に使う設定とは共有しない。
	layout.Panels = slices.Clone(layout.Panels)
	var img *image.RGBA
	var err error
	switch opts.Mode {
	case appcore.ScheduledSpoutDolly:
		img, _, err = a.fixedDollyImage(ctx, cfg, layout, cfg.ScheduledDollyViews(), opts.NativeLocal, opts.SkipBackup, opts.Fast, &frame, nil)
	case appcore.ScheduledSpoutSenders:
		img, err = scheduledSenderImage(ctx, cfg.AutoCapture.Stream, layout)
	default:
		return nil, "", fmt.Errorf("マルチカメラの撮影方式を確認してください")
	}
	release() // 退避・受信終了後は、保存や投稿の完了を待たずに手動撮影できる。
	if err != nil {
		return nil, frame.parkingNotice, err
	}
	if err := ctx.Err(); err != nil {
		return nil, frame.parkingNotice, err
	}
	a.noteSpoutFrame()
	comparison = comparison.ForBatch(cfg)
	if comparison != nil && cfg.AutoCapture.Presence.WatchOutputLog {
		comparison.ObserveWorld(appcore.SnapshotVRChatWorld(cfg.AutoCapture.Presence.OutputLogDirectory))
	}
	return []appcore.Result{comparison.ProcessCollage(cfg, img)}, frame.parkingNotice, nil
}

// 指定された送信元だけを読み、見つからなくても別のカメラに切り替えない。
func scheduledSenderImage(parent context.Context, cfg appcore.AutoCaptureStreamConfig, layout collage.Layout) (*image.RGBA, error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	stream, err := appcore.NewCollageStream(ctx, cfg, layout, false)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	img, _, err := stream.Frame()
	if err != nil {
		return nil, fmt.Errorf("Spoutの送信元を確認してください。%w", err)
	}
	return img, nil
}
