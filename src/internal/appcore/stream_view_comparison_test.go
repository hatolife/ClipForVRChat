package appcore

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func streamComparisonImage(shift, noise int) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, 128, 72))
	for y := 0; y < im.Rect.Dy(); y++ {
		for x := 0; x < im.Rect.Dx(); x++ {
			v := uint8((x+shift)%128 + noise)
			im.SetRGBA(x, y, color.RGBA{v, uint8(y*2 + noise), v, 255})
		}
	}
	return im
}

func TestStreamViewComparison(t *testing.T) {
	first := streamComparisonImage(0, 0)
	for _, tc := range []struct {
		name      string
		next      image.Image
		unchanged bool
	}{
		{"noise", streamComparisonImage(0, 1), true},
		{"shift with same histogram", streamComparisonImage(64, 0), false},
		{"resolution change", image.NewRGBA(image.Rect(0, 0, 129, 72)), false},
		{"change then return", streamComparisonImage(0, 9), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c streamViewComparison
			c.observe(first)
			if c.unchanged(1) || c.unchanged(2) {
				t.Fatal("incomplete comparison")
			}
			c.observe(tc.next)
			c.observe(first)
			if c.unchanged(3) != tc.unchanged {
				t.Fatalf("unexpected comparison for %s", tc.name)
			}
		})
	}
}

func TestStreamViewWarningDoesNotChangeCapture(t *testing.T) {
	for _, stage := range []string{"missing pose", "stale pose", "moved", "fresh pose", "same target", "nearby", "no feedback source", "disabled"} {
		t.Run(stage, func(t *testing.T) {
			preserveBatchTestHooks(t)
			cfg := retentionConfig(t)
			cfg.AutoCapture.Restore.Enabled = false
			second := cfg.AutoCapture.Views[0]
			second.ID, second.Name = "other", "second"
			second.Pose.Position.Y = 2
			switch stage {
			case "same target":
				second.Pose.Position.Y = 0
			case "nearby":
				second.Pose.Position.Y = .1
			}
			cfg.AutoCapture.Views = append(cfg.AutoCapture.Views, second)
			trace := monitorRetention(t)
			warnings, captures := 0, 0
			r := AutoCaptureRunner{Config: cfg, RequireSession: true, OnUnchangedViews: func() { warnings++ }}
			if stage == "disabled" {
				r.OnUnchangedViews = nil
			}
			if stage != "no feedback source" {
				r.Feedback.Pose = func() (CameraPoseConfig, time.Time, uint64) {
					var at time.Time
					switch stage {
					case "fresh pose":
						at = time.Now()
					case "stale pose":
						at = time.Now().Add(-time.Hour)
					}
					return second.Pose, at, 0
				}
			}
			autoCaptureListSpoutSenders = func(context.Context, AutoCaptureStreamConfig, string) (SpoutListResult, error) {
				return SpoutListResult{OK: true, Senders: []SpoutSenderInfo{{Name: "VRCSender1"}}}, nil
			}
			autoCaptureStartSpoutSession = func(_ context.Context, _ AutoCaptureStreamConfig, dir, _ string) (autoCaptureSpoutSession, error) {
				return &retentionSession{&batchTestSession{
					capture: func() (spoutCaptureSessionResponse, error) {
						captures++
						return spoutCaptureSessionResponse{Index: captures, SpoutCaptureResult: SpoutCaptureResult{OK: true, Frame: int64(100 + captures)}}, nil
					},
					finish: func() (map[int]SpoutCaptureResult, error) {
						trace.assertReleased(t)
						output := map[int]SpoutCaptureResult{}
						for i := 1; i <= captures; i++ {
							path := filepath.Join(dir, fmt.Sprintf("frame-%04d.png", i))
							shift := 0
							if stage == "moved" && i == 2 {
								shift = 64
							}
							var buf bytes.Buffer
							if err := png.Encode(&buf, streamComparisonImage(shift, i)); err != nil {
								t.Fatal(err)
							}
							if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
								t.Fatal(err)
							}
							output[i] = SpoutCaptureResult{OK: true, OutputPath: path, Width: 128, Height: 72}
						}
						return output, nil
					}, abort: func() {},
				}}, nil
			}
			results, err := r.RunOnce(context.Background())
			if err != nil || len(results) != 2 || captures != 2 {
				t.Fatalf("shots=%d results=%d err=%v", captures, len(results), err)
			}
			trace.assertReleased(t)
			if len(trace.poses) != 2 || trace.poses[0] != 0 || trace.poses[1] != float32(second.Pose.Position.Y) {
				t.Fatalf("modified positions %v", trace.poses)
			}
			for _, res := range results {
				if _, err := os.Stat(res.SourcePath); err != nil || res.Error != "" {
					t.Fatalf("missing image %v %s", err, res.Error)
				}
			}
			want := 0
			if stage == "missing pose" || stage == "stale pose" {
				want = 1
			}
			if warnings != want {
				t.Fatalf("warnings %d, want %d", warnings, want)
			}
		})
	}
}
