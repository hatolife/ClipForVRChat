package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

func (a *App) GetHistory() ([]appcore.HistoryEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	history, err := appcore.LoadHistoryWithManagedOutputDir(appcore.HistoryPath(a.configPath), filepath.Dir(a.configPath), managedOutputDir(a.configPath, a.state.Config))
	if err != nil {
		return nil, err
	}
	a.state.History = history
	return history, nil
}

func (a *App) MarkHistoryCleared(ids []string) ([]appcore.HistoryEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	history, err := appcore.MarkHistoryCleared(appcore.HistoryPath(a.configPath), ids)
	if err != nil {
		return history, err
	}
	a.state.History = history
	return history, nil
}

func (a *App) SetHistoryPinned(id string, pinned bool) ([]appcore.HistoryEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	history, err := appcore.SetHistoryPinned(appcore.HistoryPath(a.configPath), id, pinned)
	if err != nil {
		return history, err
	}
	a.state.History = history
	return history, nil
}

func (a *App) DeleteDiscordHistoryEntries(ids []string) ([]appcore.HistoryEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	history, err := appcore.LoadHistory(appcore.HistoryPath(a.configPath))
	if err != nil {
		return history, err
	}
	cfg, err := appcore.LoadConfig(a.configPath)
	if err != nil {
		return history, err
	}
	idSet := make(map[string]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	for i := range history {
		if !idSet[history[i].ID] || history[i].Pinned {
			continue
		}
		if history[i].DiscordDeleted || !appcore.IsTrustedDiscordImageURL(history[i].URL) || history[i].DiscordWebhookID == "" || history[i].DiscordMessageID == "" {
			continue
		}
		token := discordWebhookTokenForHistoryEntry(cfg, history[i].DiscordWebhookID)
		if token == "" {
			err := fmt.Errorf("Discord削除に必要なWebhook tokenを現在の設定から解決できません。Webhook設定が変更された可能性があります。履歴またはローカルファイルの削除は別操作で実行できます。")
			if saveErr := appcore.SaveHistory(appcore.HistoryPath(a.configPath), history); saveErr != nil {
				return history, fmt.Errorf("%v; 履歴保存にも失敗しました: %w", err, saveErr)
			}
			a.state.History = history
			return history, err
		}
		if err := deleteDiscordMessage(history[i].DiscordWebhookID, token, history[i].DiscordMessageID); err != nil {
			if saveErr := appcore.SaveHistory(appcore.HistoryPath(a.configPath), history); saveErr != nil {
				return history, fmt.Errorf("%v; 履歴保存にも失敗しました: %w", err, saveErr)
			}
			a.state.History = history
			return history, err
		}
		history[i].DiscordDeleted = true
		history[i].DeletedAt = time.Now().Format(time.RFC3339)
	}
	if err := appcore.SaveHistory(appcore.HistoryPath(a.configPath), history); err != nil {
		return history, err
	}
	a.state.History = history
	return history, nil
}

func discordWebhookTokenForHistoryEntry(cfg appcore.Config, webhookID string) string {
	for _, rawURL := range []string{
		cfg.Discord.WebhookURL,
		cfg.AutoPhoto.WebhookURL,
		cfg.ScreenshotAutoPost.WebhookURL,
		cfg.AutoCapture.Discord.WebhookURL,
	} {
		id, token := appcore.ParseWebhookURL(rawURL)
		if id == webhookID {
			return token
		}
	}
	return ""
}

func (a *App) DeleteLocalHistoryFiles(ids []string) ([]appcore.HistoryEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	history, _, err := appcore.DeleteLocalHistoryFilesWithManagedOutputDir(appcore.HistoryPath(a.configPath), ids, managedOutputDir(a.configPath, a.state.Config))
	if err != nil {
		return history, err
	}
	a.state.History = history
	return history, nil
}

func (a *App) DeleteHistoryEntries(ids []string) ([]appcore.HistoryEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	history, _, err := appcore.DeleteHistoryEntries(appcore.HistoryPath(a.configPath), ids)
	if err != nil {
		return history, err
	}
	a.state.History = history
	return history, nil
}

func (a *App) PurgeDeletedHistoryEntries() ([]appcore.HistoryEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg, err := appcore.LoadConfig(a.configPath)
	if err != nil {
		return a.state.History, err
	}
	history, _, err := appcore.PurgeDiscordDeletedHistory(appcore.HistoryPath(a.configPath), cfg.Output.DeleteOutputOnHistoryPurge)
	if err != nil {
		return history, err
	}
	a.state.History = history
	return history, nil
}

func (a *App) refreshHistory() {
	if history, err := appcore.LoadHistoryWithManagedOutputDir(appcore.HistoryPath(a.configPath), filepath.Dir(a.configPath), managedOutputDir(a.configPath, a.state.Config)); err == nil {
		a.state.History = history
	}
}

func managedOutputDir(configPath string, cfg appcore.Config) string {
	outputDir := strings.TrimSpace(cfg.Image.OutputDirectory)
	if outputDir == "" {
		outputDir = "./output"
	}
	if filepath.IsAbs(outputDir) {
		return outputDir
	}
	return filepath.Join(filepath.Dir(configPath), outputDir)
}

func (a *App) RevealFileInExplorer(path string) error {
	target, err := explorerRevealPath(path, filepath.Dir(a.configPath), a.state.Config.Image.OutputDirectory)
	if err != nil {
		return err
	}
	return revealFileInExplorer(target)
}

func explorerRevealPath(path string, baseDir string, outputDir string) (string, error) {
	cleaned := appcore.ResolveManagedHistoryOutputPath(path, baseDir, outputDir)
	if cleaned == "" {
		return "", fmt.Errorf("保存済みファイルがありません")
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return "", err
	}
	stat, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("保存済みファイルを確認できません: %w", err)
	}
	if stat.IsDir() {
		return "", fmt.Errorf("保存済み画像ファイルではありません: %s", abs)
	}
	return abs, nil
}

// RevealHistoryFile は履歴に載っている画像の保存先を開く。
func (a *App) RevealHistoryFile(id string) error {
	history, err := appcore.LoadHistory(appcore.HistoryPath(a.configPath))
	if err != nil {
		return err
	}
	for _, entry := range history {
		if entry.ID != id {
			continue
		}
		path := historyImagePath(a.configPath, entry)
		if path == "" {
			return fmt.Errorf("画像ファイルが見つかりません。移動または削除された可能性があります。")
		}
		return revealFileInExplorer(path)
	}
	return fmt.Errorf("写真が見つかりません。")
}

func historyImagePath(configPath string, entry appcore.HistoryEntry) string {
	baseDir := filepath.Dir(configPath)
	for _, candidate := range []string{entry.OutputPath, entry.SourcePath} {
		path := appcore.ResolveHistoryOutputPath(candidate, baseDir)
		if strings.TrimSpace(path) == "" {
			continue
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}
