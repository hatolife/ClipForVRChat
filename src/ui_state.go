package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

// Mode は画面が最初に開く場所や、結果の見せ方を表す。
type Mode string

const (
	ModeProcess  Mode = "process"
	ModeSettings Mode = "settings"
	ModeResults  Mode = "results"
	ModeError    Mode = "error"
)

// UIState は画面へまとめて渡す状態を表す。
type UIState struct {
	Mode                   Mode                   `json:"mode"`
	Message                string                 `json:"message"`
	ConfigPath             string                 `json:"configPath"`
	Config                 appcore.Config         `json:"config"`
	SettingsBaselineConfig *appcore.Config        `json:"settingsBaselineConfig,omitempty"`
	UnsavedSettingsDraft   bool                   `json:"unsavedSettingsDraft,omitempty"`
	Results                []appcore.Result       `json:"results"`
	History                []appcore.HistoryEntry `json:"history"`
	PendingPaths           []string               `json:"pendingPaths"`
	ProcessOnSave          bool                   `json:"processOnSave"`
}

// initialUIState は設定と起動時の引数から最初の状態を作り、画面を開く必要があるかを返す。
// 引数の画像はここで処理する。
func initialUIState(configPath string, args []string) (UIState, bool) {
	state := UIState{
		Mode:       ModeResults,
		ConfigPath: configPath,
	}

	configExists := appcore.ConfigExists(configPath)
	cfg, err := appcore.LoadConfig(configPath)
	if err != nil {
		state.Mode = ModeError
		state.Message = fmt.Sprintf("設定を読み込めませんでした: %v", err)
		state.Config = appcore.DefaultConfig()
		return state, true
	}
	state.Config = cfg
	if history, err := appcore.LoadHistoryWithManagedOutputDir(appcore.HistoryPath(configPath), filepath.Dir(configPath), managedOutputDir(configPath, cfg)); err == nil {
		state.History = history
	}
	if draft, ok, reason, diffPaths, err := loadSettingsDraftForConfig(configPath, cfg, configExists); err != nil {
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(configPath), "settings draft load error: %v", err)
	} else if ok {
		baseline := cfg
		state.Mode = ModeSettings
		state.Message = "保存されていない設定の一時変更を復元しました。保存するまで設定ファイルには反映されません。"
		state.Config = draft
		state.SettingsBaselineConfig = &baseline
		state.UnsavedSettingsDraft = true
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(configPath), "settings draft restored: diff_paths=%s", strings.Join(diffPaths, ","))
	} else if reason != "" {
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(configPath), "settings draft ignored: %s", reason)
	}

	if !configExists {
		state.Mode = ModeSettings
		state.Message = "初回起動です。設定を確認して保存すると、続けて通常処理を実行します。"
		state.PendingPaths = args
		state.ProcessOnSave = len(args) > 0
		return state, true
	}

	if len(args) == 0 {
		return state, true
	}

	state.Config = cfg
	state.SettingsBaselineConfig = nil
	state.UnsavedSettingsDraft = false
	results, err := appcore.Processor{Config: cfg.ForSource(appcore.SourceManual)}.ProcessPaths(args)
	if err != nil {
		state.Mode = ModeError
		state.Message = err.Error()
		return state, true
	}
	copyErr := copySingleURLIfNeeded(cfg, results)
	appcore.AnnotateResultsWithVRChatContext(cfg, results)
	if history, err := appcore.AddResultsToHistory(appcore.HistoryPath(configPath), results); err == nil {
		state.History = history
	}

	state.Results = results
	if shouldExitWithoutUI(cfg, results, copyErr) {
		return state, false
	}
	if hasErrors(results) {
		state.Mode = ModeError
		state.Message = "処理中にエラーが発生しました。内容を確認してください。"
	} else {
		state.Mode = ModeResults
		state.Message = resultMessage(cfg, results, copyErr)
	}
	return state, true
}
