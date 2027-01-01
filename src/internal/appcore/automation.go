package appcore

// 画像の種類。履歴の分類と、種類ごとの処理の切り替えに使う。
const (
	SourceManual      = "manual"
	SourcePhoto       = "photo"
	SourceScreenshot  = "screenshot"
	SourceAutoCapture = "autoCapture"
)

// AutomationConfig は画像の種類ごとの処理を表す。
// 手で入れた画像の保存、投稿、コピー、QR読み取りは従来どおりOutputConfigが持つ。
type AutomationConfig struct {
	ManualResize *bool                     `json:"manualResize,omitempty"`
	Photo        *ImageActionsConfig       `json:"photo,omitempty"`
	Screenshot   *ImageActionsConfig       `json:"screenshot,omitempty"`
	AutoCapture  *AutoCaptureActionsConfig `json:"autoCapture,omitempty"`
}

type ImageActionsConfig struct {
	Resize        bool `json:"resize"`
	SaveLocal     bool `json:"saveLocal"`
	UploadDiscord bool `json:"uploadDiscord"`
	CopyURL       bool `json:"copyUrl"`
	DetectQR      bool `json:"detectQr"`
}

// AutoCaptureActionsConfig は自動撮影に追加できる処理を表す。投稿は AutoCapture.Discord、見送りは AutoCapture.Similarity で設定する。
type AutoCaptureActionsConfig struct {
	Resize   bool `json:"resize"`
	CopyURL  bool `json:"copyUrl"`
	DetectQR bool `json:"detectQr"`
}

// normalizeAutomation は種類ごとの設定がない古い設定ファイルへ、更新前と同じ動作になる値を補う。
func (c *Config) normalizeAutomation() {
	if c.Automation.ManualResize == nil {
		c.Automation.ManualResize = boolConfigPtr(true)
	}
	inherited := ImageActionsConfig{
		Resize:        true,
		SaveLocal:     c.Output.SaveLocal,
		UploadDiscord: c.Output.UploadDiscord,
		DetectQR:      c.Output.DetectQRCodeURLs,
	}
	if c.Automation.Photo == nil {
		actions := inherited
		c.Automation.Photo = &actions
	}
	if c.Automation.Screenshot == nil {
		actions := inherited
		c.Automation.Screenshot = &actions
	}
	if c.Automation.AutoCapture == nil {
		c.Automation.AutoCapture = &AutoCaptureActionsConfig{}
	}
}

// ForSource は指定した種類の画像へ適用する設定を返す。
func (c Config) ForSource(source string) Config {
	c.Normalize()
	c.Source = source
	switch source {
	case SourcePhoto:
		c.applyImageActions(*c.Automation.Photo)
	case SourceScreenshot:
		c.applyImageActions(*c.Automation.Screenshot)
	case SourceAutoCapture:
		actions := *c.Automation.AutoCapture
		c.Image.SkipResize = !actions.Resize
		c.Output.CopySingleURLToClipboard = actions.CopyURL
		c.Output.DetectQRCodeURLs = actions.DetectQR
	default:
		c.Image.SkipResize = !*c.Automation.ManualResize
	}
	return c
}

func (c *Config) applyImageActions(actions ImageActionsConfig) {
	c.Image.SkipResize = !actions.Resize
	c.Output.SaveLocal = actions.SaveLocal
	c.Output.UploadDiscord = actions.UploadDiscord
	c.Output.CopySingleURLToClipboard = actions.CopyURL
	c.Output.DetectQRCodeURLs = actions.DetectQR
}
