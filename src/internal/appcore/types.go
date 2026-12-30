package appcore

type Mode string

const (
	ModeProcess  Mode = "process"
	ModeSettings Mode = "settings"
	ModeResults  Mode = "results"
	ModeError    Mode = "error"
)

type UIState struct {
	Mode                   Mode           `json:"mode"`
	Message                string         `json:"message"`
	ConfigPath             string         `json:"configPath"`
	Config                 Config         `json:"config"`
	SettingsBaselineConfig *Config        `json:"settingsBaselineConfig,omitempty"`
	UnsavedSettingsDraft   bool           `json:"unsavedSettingsDraft,omitempty"`
	Results                []Result       `json:"results"`
	History                []HistoryEntry `json:"history"`
	PendingPaths           []string       `json:"pendingPaths"`
	ProcessOnSave          bool           `json:"processOnSave"`
}

type Result struct {
	SourcePath       string   `json:"sourcePath"`
	Name             string   `json:"name"`
	OutputPath       string   `json:"outputPath"`
	URL              string   `json:"url"`
	QRURLs           []string `json:"qrUrls"`
	Thumbnail        string   `json:"thumbnail"`
	Error            string   `json:"error"`
	Warnings         []string `json:"warnings,omitempty"`
	HistoryID        string   `json:"historyId"`
	DiscordMessageID string   `json:"discordMessageId"`
	DiscordWebhookID string   `json:"discordWebhookId"`
	DiscordToken     string   `json:"-"`
	Kind             string   `json:"kind,omitempty"`
	TakenAt          string   `json:"takenAt,omitempty"`
	WorldID          string   `json:"worldId,omitempty"`
	WorldName        string   `json:"worldName,omitempty"`
	WorldJoinedAt    string   `json:"worldJoinedAt,omitempty"`
	Users            []string `json:"users,omitempty"`
	ViewID           string   `json:"viewId,omitempty"`
	ViewName         string   `json:"viewName,omitempty"`
	Width            int      `json:"width,omitempty"`
	Height           int      `json:"height,omitempty"`
	Bytes            int64    `json:"bytes,omitempty"`
}

type ProgressEvent struct {
	Index  int    `json:"index"`
	Total  int    `json:"total"`
	Stage  string `json:"stage"`
	Result Result `json:"result"`
}

type ProcessRequest struct {
	Paths []string `json:"paths"`
}
