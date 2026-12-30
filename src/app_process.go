package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

func (a *App) ClearResults() UIState {
	a.mu.Lock()
	defer a.mu.Unlock()
	var ids []string
	for _, result := range a.state.Results {
		if result.HistoryID != "" {
			ids = append(ids, result.HistoryID)
		}
	}
	if len(ids) > 0 {
		if history, err := a.state.Config.HistoryOutputs().MarkCleared(appcore.HistoryPath(a.configPath), ids); err == nil {
			a.state.History = history
		}
	}
	a.state.Mode = ModeResults
	a.state.Message = ""
	a.state.Results = nil
	a.state.PendingPaths = nil
	a.state.ProcessOnSave = false
	return a.state
}

func (a *App) SaveConfigAndProcess(cfg appcore.Config, paths []string) (UIState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.saveConfigLocked(cfg); err != nil {
		return a.state, err
	}
	a.logProcessingStartLocked("save_config_and_process", cfg, len(paths))
	cfg = cfg.ForSource(appcore.SourceManual)
	results, err := appcore.Processor{Config: cfg}.ProcessPaths(paths)
	if err != nil {
		a.logUserActionLocked("process_error", err.Error())
		a.state.Mode = ModeError
		a.state.Message = err.Error()
		return a.state, nil
	}
	copyErr := copySingleURLIfNeeded(cfg, results)
	appcore.AnnotateResultsWithVRChatContext(cfg, results)
	if history, historyErr := cfg.HistoryOutputs().AddResults(appcore.HistoryPath(a.configPath), results); historyErr == nil {
		a.state.History = history
	}
	visibleResults := userVisibleResults(results)
	a.state.Results = visibleResults
	a.state.PendingPaths = nil
	a.state.ProcessOnSave = false
	if hasResultErrors(results) {
		a.state.Mode = ModeError
		a.state.Message = "処理中にエラーが発生しました。内容を確認してください。"
	} else {
		a.state.Mode = ModeResults
		a.state.Message = resultMessage(cfg, visibleResults, copyErr)
	}
	a.logProcessingResultLocked("save_config_and_process", results, visibleResults, a.state.Message)
	return a.state, nil
}

func (a *App) ProcessToState(paths []string) (UIState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if hasJSONPath(paths) {
		a.state.Mode = ModeError
		a.state.Message = "画像ファイルと設定ファイルが混在しています。設定編集と画像処理は別々に実行してください。"
		a.state.Results = nil
		return a.state, nil
	}
	cfg, err := appcore.LoadConfig(a.configPath)
	if err != nil {
		return a.state, err
	}
	source := "drop"
	if len(paths) == 0 {
		source = "clipboard"
	}
	a.logProcessingStartLocked(source, cfg, len(paths))
	results, err := appcore.Processor{Config: cfg.ForSource(appcore.SourceManual)}.ProcessPathsWithProgress(paths, func(event appcore.ProgressEvent) {
		a.emit("process:progress", event)
	})
	if err != nil {
		a.logUserActionLocked("process_error", err.Error())
		a.state.Mode = ModeError
		a.state.Message = err.Error()
		a.state.Results = nil
		return a.state, nil
	}
	copyErr := copySingleURLIfNeeded(cfg, results)
	appcore.AnnotateResultsWithVRChatContext(cfg, results)
	if history, historyErr := cfg.HistoryOutputs().AddResults(appcore.HistoryPath(a.configPath), results); historyErr == nil {
		a.state.History = history
	}
	a.state.Config = cfg
	visibleResults := userVisibleResults(results)
	a.state.Results = visibleResults
	if hasResultErrors(results) {
		a.state.Mode = ModeError
		a.state.Message = "処理中にエラーが発生しました。内容を確認してください。"
	} else {
		a.state.Mode = ModeResults
		a.state.Message = resultMessage(cfg, visibleResults, copyErr)
	}
	a.logProcessingResultLocked(source, results, visibleResults, a.state.Message)
	return a.state, nil
}

func (a *App) Process(paths []string) ([]appcore.Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg, err := appcore.LoadConfig(a.configPath)
	if err != nil {
		return nil, err
	}
	a.logProcessingStartLocked("process_api", cfg, len(paths))
	cfg = cfg.ForSource(appcore.SourceManual)
	results, err := appcore.Processor{Config: cfg}.ProcessPaths(paths)
	if err != nil {
		a.logUserActionLocked("process_error", err.Error())
		return nil, err
	}
	_ = copySingleURLIfNeeded(cfg, results)
	appcore.AnnotateResultsWithVRChatContext(cfg, results)
	_, _ = cfg.HistoryOutputs().AddResults(appcore.HistoryPath(a.configPath), results)
	a.logProcessingResultLocked("process_api", results, userVisibleResults(results), "")
	return results, nil
}

func hasResultErrors(results []appcore.Result) bool {
	for _, result := range results {
		if result.Error != "" {
			return true
		}
	}
	return false
}

func userVisibleResults(results []appcore.Result) []appcore.Result {
	visible := make([]appcore.Result, 0, len(results))
	for _, result := range results {
		if appcore.ResultHasUserVisibleWork(result) {
			visible = append(visible, result)
		}
	}
	return visible
}

func (a *App) logProcessingStartLocked(source string, cfg appcore.Config, inputCount int) {
	appcore.AppendDiagnosticLog(
		appcore.DiagnosticLogPath(a.configPath),
		"process start source=%q input_count=%d save_local=%t upload_discord=%t detect_qr=%t copy_single_url=%t output_format=%q",
		source,
		inputCount,
		cfg.Output.SaveLocal,
		cfg.Output.UploadDiscord,
		cfg.Output.DetectQRCodeURLs,
		cfg.Output.CopySingleURLToClipboard,
		cfg.Image.OutputFormat,
	)
}

func (a *App) logProcessingResultLocked(source string, results []appcore.Result, visibleResults []appcore.Result, message string) {
	discordCount := 0
	localCount := 0
	qrCount := 0
	errorCount := 0
	for _, result := range results {
		if result.URL != "" {
			discordCount++
		}
		if result.OutputPath != "" {
			localCount++
		}
		if len(result.QRURLs) > 0 {
			qrCount++
		}
		if result.Error != "" {
			errorCount++
		}
	}
	appcore.AppendDiagnosticLog(
		appcore.DiagnosticLogPath(a.configPath),
		"process result source=%q total=%d visible=%d discord=%d local=%d qr=%d errors=%d message=%q",
		source,
		len(results),
		len(visibleResults),
		discordCount,
		localCount,
		qrCount,
		errorCount,
		message,
	)
}

func resultMessage(cfg appcore.Config, results []appcore.Result, copyErr error) string {
	if len(results) == 0 {
		return noVisibleResultMessage(cfg)
	}
	if len(results) == 1 && results[0].URL != "" && cfg.Output.CopySingleURLToClipboard {
		if copyErr != nil {
			return fmt.Sprintf("画像URLを取得しましたが、クリップボードへコピーできませんでした: %v サムネイルをクリックすると再コピーできます。", copyErr)
		}
		return "画像URLをクリップボードにコピーしました。"
	}
	if len(results) == 1 && results[0].URL == "" && results[0].Error == "" {
		var parts []string
		if results[0].OutputPath != "" {
			parts = append(parts, "縮小画像を保存しました")
		}
		if len(results[0].QRURLs) > 0 {
			parts = append(parts, "QRコードURLを取得しました")
		}
		if len(parts) == 0 {
			parts = append(parts, "処理しました")
		}
		return strings.Join(parts, "。") + "。"
	}
	actions := map[string]bool{}
	for _, result := range results {
		if result.URL != "" {
			actions["Discordへ投稿"] = true
		}
		if result.OutputPath != "" {
			actions["ローカル保存"] = true
		}
		if len(result.QRURLs) > 0 {
			actions["QRコードURL取得"] = true
		}
	}
	var parts []string
	for _, label := range []string{"Discordへ投稿", "ローカル保存", "QRコードURL取得"} {
		if actions[label] {
			parts = append(parts, label)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "、") + "を行いました。"
	}
	return ""
}

func noVisibleResultMessage(cfg appcore.Config) string {
	if !cfg.Output.UploadDiscord && !cfg.Output.SaveLocal && !cfg.Output.DetectQRCodeURLs {
		return "実行された処理はありません。Discord投稿、ローカル保存、QRコードURL取得がすべてOFFのため、表示できる処理結果がありません。設定を確認してください。"
	}
	if cfg.Output.DetectQRCodeURLs && !cfg.Output.UploadDiscord && !cfg.Output.SaveLocal {
		return "表示できる処理結果はありません。QRコードURL取得はONですが、この画像からURLを取得できませんでした。Discord投稿またはローカル保存をONにすると、画像の処理結果も残せます。"
	}
	var disabled []string
	if !cfg.Output.UploadDiscord {
		disabled = append(disabled, "Discord投稿")
	}
	if !cfg.Output.SaveLocal {
		disabled = append(disabled, "ローカル保存")
	}
	if !cfg.Output.DetectQRCodeURLs {
		disabled = append(disabled, "QRコードURL取得")
	}
	if len(disabled) > 0 {
		return fmt.Sprintf("表示できる処理結果はありません。%sがOFFのため、今回の画像では結果として残せる処理がありませんでした。設定を確認してください。", strings.Join(disabled, "、"))
	}
	return "表示できる処理結果はありません。"
}

func hasJSONPath(paths []string) bool {
	for _, path := range paths {
		if strings.EqualFold(filepath.Ext(path), ".json") {
			return true
		}
	}
	return false
}
