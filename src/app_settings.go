package main

import (
	"fmt"
	"strings"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

func (a *App) LoadConfig() (appcore.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return appcore.LoadConfig(a.configPath)
}

func (a *App) SaveConfig(cfg appcore.Config) (appcore.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.saveConfigLocked(cfg); err != nil {
		return a.state.Config, err
	}
	return a.state.Config, nil
}

func (a *App) saveConfigLocked(cfg appcore.Config) error {
	cfg.Normalize()
	if err := appcore.SaveConfig(a.configPath, cfg); err != nil {
		a.logSettingsSaveErrorLocked(err)
		return err
	}
	if err := removeSettingsDraft(); err != nil {
		a.logLifecycleLocked("settings draft remove after save failed: %v", err)
	}
	a.settingsDraftDirty = false
	a.state.Config = cfg
	a.state.Message = ""
	a.state.SettingsBaselineConfig = nil
	a.state.UnsavedSettingsDraft = false
	a.state.Results = nil
	a.link.Restart(a.ctx, cfg)
	a.applyWatcherConfigLocked(cfg)
	a.logSettingsSavedConfigLocked(cfg)
	return nil
}

// ApplyConfig は画面での変更をすぐ保存する。撮影の予定が変わらない限り、次の撮影までの時間は進め続ける。
func (a *App) ApplyConfig(cfg appcore.Config) (appcore.Config, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settingsDraftDirty {
		return a.state.Config, fmt.Errorf("設定画面に保存していない変更があります。先に保存するか、破棄してください。")
	}
	cfg.Normalize()
	if err := appcore.SaveConfig(a.configPath, cfg); err != nil {
		a.logSettingsSaveErrorLocked(err)
		return a.state.Config, err
	}
	a.state.Config = cfg
	a.link.Restart(a.ctx, cfg)
	a.applyWatcherConfigLocked(cfg)
	a.logSettingsSavedConfigLocked(cfg)
	return a.state.Config, nil
}

func (a *App) saveAutoCaptureConfigFromSettingsLocked(cfg appcore.Config) error {
	cfg.Normalize()
	if err := appcore.SaveConfig(a.configPath, cfg); err != nil {
		a.logSettingsSaveErrorLocked(err)
		return err
	}
	if err := removeSettingsDraft(); err != nil {
		a.logLifecycleLocked("settings draft remove after save failed: %v", err)
	}
	a.settingsDraftDirty = false
	a.state.Config = cfg
	a.state.ConfigPath = a.configPath
	a.state.SettingsBaselineConfig = nil
	a.state.UnsavedSettingsDraft = false
	a.link.Restart(a.ctx, cfg)
	a.applyWatcherConfigLocked(cfg)
	a.logSettingsSavedConfigLocked(cfg)
	return nil
}

func (a *App) OpenSettings(path string) (UIState, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cfg, err := appcore.LoadConfig(a.configPath)
	if err != nil {
		return a.state, err
	}
	if strings.TrimSpace(path) != "" {
		importedCfg, err := appcore.LoadConfig(path)
		if err != nil {
			return a.state, err
		}
		baseline := cfg
		a.state.Mode = ModeSettings
		a.state.Message = ""
		a.state.ConfigPath = a.configPath
		a.state.Config = importedCfg
		a.state.SettingsBaselineConfig = &baseline
		a.state.UnsavedSettingsDraft = true
		a.state.Results = nil
		a.state.PendingPaths = nil
		a.state.ProcessOnSave = false
		a.settingsDraftDirty = true
		if err := saveSettingsDraftForConfig(a.configPath, importedCfg, &baseline); err != nil {
			a.logLifecycleLocked("settings draft save failed: %v", err)
		}
		return a.state, nil
	}
	a.state.Mode = ModeSettings
	a.state.Message = ""
	a.state.ConfigPath = a.configPath
	a.state.Config = cfg
	a.state.SettingsBaselineConfig = nil
	a.state.UnsavedSettingsDraft = false
	a.state.Results = nil
	a.state.PendingPaths = nil
	a.state.ProcessOnSave = false
	return a.state, nil
}

func (a *App) CloseSettings() UIState {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.SettingsBaselineConfig != nil {
		a.state.Config = *a.state.SettingsBaselineConfig
	}
	if err := removeSettingsDraft(); err != nil {
		a.logLifecycleLocked("settings draft remove on close settings failed: %v", err)
	}
	a.settingsDraftDirty = false
	a.state.Mode = ModeResults
	a.state.Message = ""
	a.state.ConfigPath = a.configPath
	a.state.SettingsBaselineConfig = nil
	a.state.UnsavedSettingsDraft = false
	a.state.Results = nil
	a.state.PendingPaths = nil
	a.state.ProcessOnSave = false
	return a.state
}

func (a *App) StoreSettingsDraft(cfg appcore.Config, dirty bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !dirty {
		cfg.Normalize()
		a.state.Config = cfg
		a.settingsDraftDirty = false
		a.state.UnsavedSettingsDraft = false
		a.state.SettingsBaselineConfig = nil
		return removeSettingsDraft()
	}
	cfg.Normalize()
	baseline := a.state.Config
	if a.state.SettingsBaselineConfig != nil {
		baseline = *a.state.SettingsBaselineConfig
	}
	diffPaths := configDiffPaths(baseline, cfg)
	if err := saveSettingsDraftForConfig(a.configPath, cfg, &baseline); err != nil {
		a.logLifecycleLocked("settings draft save failed: %v", err)
		return err
	}
	a.settingsDraftDirty = true
	a.state.UnsavedSettingsDraft = true
	a.state.Config = cfg
	a.logLifecycleLocked("settings draft saved: diff_paths=%s", strings.Join(diffPaths, ","))
	return nil
}

func (a *App) ClearSettingsDraft() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.settingsDraftDirty = false
	a.state.UnsavedSettingsDraft = false
	if a.state.SettingsBaselineConfig != nil {
		a.state.Config = *a.state.SettingsBaselineConfig
	}
	a.state.SettingsBaselineConfig = nil
	return removeSettingsDraft()
}
