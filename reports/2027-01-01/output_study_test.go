// 調査 #342。比較結果を固定し、定期撮影の出力側だけを独立に検証する。
package appcore

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSimilarityStudyOutput(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Output.UploadDiscord = true
	cfg.AutoCapture.Discord = AutoCaptureDiscordConfig{Enabled: true, IncludeImages: true}
	cfg.Discord.WebhookURL = "" // 投稿処理を通ると送信より前に設定エラーになる。
	cfg.AutoCapture.Output.Directory = t.TempDir()
	cfg.AutoCapture.Output.WriteEXIF = false
	cfg.AutoCapture.Output.WriteSidecarJSON = true
	finalize := func(c Config, id string) Result {
		path := filepath.Join(c.AutoCapture.Output.Directory, id+".png")
		writeTestPNG(t, path, 128, 64)
		view := CameraViewConfig{ID: id, Name: id, CoordinateSpace: "world"}
		return (AutoCaptureRunner{Config: c}).finalizeAutoCaptureImage(path, "test", id,
			view, nil, nil, "unknown", AutoCaptureVRChatMetadata{}, SpoutCaptureResult{})
	}
	composite := func(c Config) Result {
		return ProcessScheduledCollage(c, image.NewRGBA(image.Rect(0, 0, 128, 64)))
	}
	for _, result := range []Result{finalize(cfg, "control"), composite(cfg)} {
		if !strings.Contains(result.Error, "Webhook") {
			t.Fatal("対照群がDiscordの設定チェックを通っていない")
		}
	}
	// この回の設定だけで投稿を止める。永続設定、自動化の他の入力には触れない。
	skip := cfg
	skip.AutoCapture.Discord.Enabled = false
	single := finalize(skip, "single")
	if _, err := os.Stat(single.OutputPath + ".json"); err != nil {
		t.Fatal(err)
	}
	results := []Result{single, composite(skip)}
	l := testLayout()
	l.OnlyComposite = false
	skip.ScheduledCollage = &l
	skip.AutoCapture.Views = []CameraViewConfig{{ID: "a", SortOrder: 1}, {ID: "b", SortOrder: 2}}
	seq, err := RunCollageBatch(t.Context(), AutoCaptureRunner{Config: skip}, func(r AutoCaptureRunner, _ context.Context) ([]Result, error) {
		return []Result{finalize(r.Config, "a"), finalize(r.Config, "b")}, nil
	})
	if err != nil || len(seq) != 3 {
		t.Fatalf("順次撮影の合成に失敗、結果数 %d、エラー %v", len(seq), err)
	}
	results = append(results, seq...)
	for _, r := range results {
		if r.Error != "" || r.URL != "" || r.DiscordMessageID != "" || !ResultHasUserVisibleWork(r) {
			t.Fatalf("保存だけの結果が不正 %s %s", r.Name, r.Error)
		}
		if _, err := os.Stat(r.OutputPath); err != nil {
			t.Fatal(err)
		}
	}
	if !cfg.AutoCapture.Discord.Enabled || !cfg.Output.UploadDiscord {
		t.Fatal("元の投稿設定が変化した")
	}
}
