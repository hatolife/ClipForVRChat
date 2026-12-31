package appcore

import "slices"

// ScheduledSpoutConfig はマルチカメラの定期撮影で使うSpoutの設定。
// この設定がなければ従来の scheduledCollage と同じ1台での順次撮影。
type ScheduledSpoutConfig struct {
	Mode        string `json:"mode"`
	NativeLocal bool   `json:"nativeLocal,omitempty"`
	Fast        bool   `json:"fast,omitempty"`
	SkipBackup  bool   `json:"skipBackup,omitempty"`
	// 「反対側の斜め」だけは登録構図の一覧に含まれない。
	Opposite *CameraViewConfig `json:"opposite,omitempty"`
}

const (
	ScheduledSpoutDolly   = "dolly"
	ScheduledSpoutSenders = "senders"
)

// ScheduledDollyViews は登録済みの構図の変更を次の撮影に反映する。
// 通常のカメラにマルチカメラ専用の構図を追加しない。
func (c Config) ScheduledDollyViews() []CameraViewConfig {
	views := slices.Clone(c.AutoCapture.Views)
	if s := c.ScheduledSpout; s != nil && s.Opposite != nil {
		views = append(views, *s.Opposite)
	}
	return views
}
