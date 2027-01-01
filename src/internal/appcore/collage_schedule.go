package appcore

import "slices"

// MultiCameraConfig は合成の定期撮影だけが持つ設定。出力先とWebhookは共用する。
type MultiCameraConfig struct {
	Schedule      AutoCaptureScheduleConfig `json:"schedule"`
	Actions       AutoCaptureActionsConfig  `json:"actions"`
	UploadDiscord bool                      `json:"uploadDiscord"`
}

// restoreCaptureTiming imports settings saved by versions with two clocks.
// Prefer the active target. If both were running, don't increase either
// posting rate or introduce a new startup capture. Reading never writes.
func (c *Config) restoreCaptureTiming() {
	if c.MultiCamera == nil || c.ScheduledCollage == nil || !c.MultiCamera.Schedule.Enabled {
		return
	}
	camera, multi := &c.AutoCapture.Schedule, c.MultiCamera.Schedule
	if !camera.Enabled {
		*camera = multi
		camera.Enabled = false
		return
	}
	camera.normalize()
	multi.normalize()
	camera.CaptureIntervalSec = max(camera.CaptureIntervalSec, multi.CaptureIntervalSec)
	camera.InitialDelaySec = max(camera.InitialDelaySec, multi.InitialDelaySec)
	camera.CaptureOnStart = camera.CaptureOnStart && multi.CaptureOnStart
	camera.SkipIfPreviousBatchRunning = camera.SkipIfPreviousBatchRunning || multi.SkipIfPreviousBatchRunning
	if multi.MaxBatches > 0 && (camera.MaxBatches == 0 || multi.MaxBatches < camera.MaxBatches) {
		camera.MaxBatches = multi.MaxBatches
	}
}

// SharedSchedule uses one clock for the selected targets. The two enable
// flags still control which captures and destinations participate.
func (c Config) SharedSchedule() AutoCaptureScheduleConfig {
	s := c.AutoCapture.Schedule
	s.Enabled = s.Enabled || (c.ScheduledCollage != nil && c.MultiCamera != nil && c.MultiCamera.Schedule.Enabled)
	return s
}

// 旧設定はタイマーが1つ。配置があるときだけ、そのタイマーが合成用だった。
// 入力時の補完にとどめ、設定を読み込むだけではファイルを書き換えない。
func (c *Config) normalizeMultiCamera() {
	var multi MultiCameraConfig
	if c.MultiCamera == nil {
		multi.Schedule = c.AutoCapture.Schedule
		multi.Actions = *c.Automation.AutoCapture
		if c.ScheduledCollage != nil {
			multi.UploadDiscord = c.AutoCapture.Discord.Enabled
			c.AutoCapture.Schedule.Enabled = false
		}
	} else {
		multi = *c.MultiCamera
		// Keep the existing JSON shape for older versions. Only enabled is per target.
		enabled := multi.Schedule.Enabled
		multi.Schedule = c.AutoCapture.Schedule
		multi.Schedule.Enabled = enabled
	}
	if c.ScheduledCollage == nil {
		multi.Schedule.Enabled = false
	}
	c.MultiCamera = &multi
}

// ForCameraSchedule は同じ予定で撮る対象1つ分の実行設定を取り出す。
// 合成の有無を、通常カメラの構図選択や重複判定に持ち込まない。
func (c Config) ForCameraSchedule(multi bool) Config {
	if !multi {
		c.ScheduledCollage, c.ScheduledSpout = nil, nil
	} else if m := c.MultiCamera; m != nil {
		c.AutoCapture.Schedule.Enabled = m.Schedule.Enabled
		c.AutoCapture.Discord.Enabled = m.UploadDiscord
		actions := m.Actions
		c.Automation.AutoCapture = &actions
	}
	return c
}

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
