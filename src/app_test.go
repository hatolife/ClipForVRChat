package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/vrclink"
)

func TestAppGetInitialStateRefreshesHistory(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	historyPath := appcore.HistoryPath(configPath)
	if err := appcore.SaveHistory(historyPath, []appcore.HistoryEntry{{ID: "1", URL: "https://cdn.discordapp.com/attachments/1/2/a.png"}}); err != nil {
		t.Fatal(err)
	}

	app := NewApp(configPath, UIState{Mode: ModeResults})
	state := app.GetInitialState()
	if len(state.History) != 1 || state.History[0].ID != "1" {
		t.Fatalf("history = %+v", state.History)
	}
}

func TestAutoCaptureResultModePreservesSettings(t *testing.T) {
	if got := autoCaptureResultMode(ModeSettings); got != ModeSettings {
		t.Fatalf("autoCaptureResultMode(settings) = %q, want settings", got)
	}
	if got := autoCaptureResultMode(ModeError); got != ModeResults {
		t.Fatalf("autoCaptureResultMode(error) = %q, want results", got)
	}
}

func appBoolPtr(value bool) *bool {
	return &value
}

func TestAppClearResultsMarksHistoryCleared(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	history := []appcore.HistoryEntry{{ID: "h1", URL: "https://cdn.discordapp.com/attachments/1/2/a.png"}}
	if err := appcore.SaveHistory(appcore.HistoryPath(configPath), history); err != nil {
		t.Fatal(err)
	}
	app := NewApp(configPath, UIState{
		Mode:    ModeResults,
		Results: []appcore.Result{{HistoryID: "h1", URL: history[0].URL}},
	})

	state := app.ClearResults()
	if len(state.Results) != 0 {
		t.Fatalf("Results = %+v, want empty", state.Results)
	}
	loaded, err := appcore.LoadHistory(appcore.HistoryPath(configPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || !loaded[0].Cleared {
		t.Fatalf("history = %+v, want cleared", loaded)
	}
}

func TestAppSaveConfigAndOpenSettings(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	app := NewApp(configPath, UIState{Mode: ModeResults})
	cfg := appcore.DefaultConfig()
	cfg.Image.MaxWidth = 777

	if _, err := app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	state, err := app.OpenSettings("")
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != ModeSettings || state.Config.Image.MaxWidth != 777 {
		t.Fatalf("state = %+v", state)
	}
	closed := app.CloseSettings()
	if closed.Mode != ModeResults {
		t.Fatalf("closed mode = %s, want results", closed.Mode)
	}
}

func TestAppOpenSettingsImportedConfigIsPreviewUntilSaved(t *testing.T) {
	dir := t.TempDir()
	activeConfigPath := filepath.Join(dir, "config.json")
	importedConfigPath := filepath.Join(dir, "imported.json")

	activeCfg := appcore.DefaultConfig()
	activeCfg.Image.Suffix = "_active"
	if err := appcore.SaveConfig(activeConfigPath, activeCfg); err != nil {
		t.Fatal(err)
	}
	importedCfg := appcore.DefaultConfig()
	importedCfg.Image.Suffix = "_imported"
	if err := appcore.SaveConfig(importedConfigPath, importedCfg); err != nil {
		t.Fatal(err)
	}

	app := NewApp(activeConfigPath, UIState{Mode: ModeResults, Config: activeCfg, ConfigPath: activeConfigPath})
	state, err := app.OpenSettings(importedConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if app.configPath != activeConfigPath {
		t.Fatalf("configPath = %q, want %q", app.configPath, activeConfigPath)
	}
	if state.ConfigPath != activeConfigPath {
		t.Fatalf("state.ConfigPath = %q, want %q", state.ConfigPath, activeConfigPath)
	}
	if state.Config.Image.Suffix != "_imported" {
		t.Fatalf("preview suffix = %q, want _imported", state.Config.Image.Suffix)
	}
	if !state.UnsavedSettingsDraft {
		t.Fatal("imported config should be treated as an unsaved preview")
	}
	if state.SettingsBaselineConfig == nil || state.SettingsBaselineConfig.Image.Suffix != "_active" {
		t.Fatalf("baseline = %+v, want active config", state.SettingsBaselineConfig)
	}

	discarded := app.CloseSettings()
	if discarded.Mode != ModeResults {
		t.Fatalf("discarded mode = %s, want results", discarded.Mode)
	}
	if discarded.Config.Image.Suffix != "_active" {
		t.Fatalf("discarded config suffix = %q, want _active", discarded.Config.Image.Suffix)
	}

	state, err = app.OpenSettings(importedConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveConfig(state.Config); err != nil {
		t.Fatal(err)
	}
	saved, err := appcore.LoadConfig(activeConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Image.Suffix != "_imported" {
		t.Fatalf("saved active config suffix = %q, want _imported", saved.Image.Suffix)
	}

	closed := app.CloseSettings()
	if closed.Mode != ModeResults {
		t.Fatalf("closed mode = %s, want results", closed.Mode)
	}
	if closed.Config.Image.Suffix != "_imported" {
		t.Fatalf("closed config suffix = %q, want _imported", closed.Config.Image.Suffix)
	}
}

func TestAppSaveConfigWritesDiagnosticConfigSummary(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	app := NewApp(configPath, UIState{Mode: ModeSettings})
	cfg := appcore.DefaultConfig()
	cfg.Discord.WebhookURL = "https://discord.com/api/webhooks/primary-secret"
	cfg.AutoPhoto.WebhookURL = ""
	cfg.ScreenshotAutoPost.WebhookURL = ""
	cfg.AutoCapture.Discord.WebhookURL = ""

	if _, err := app.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if app.state.Mode != ModeSettings {
		t.Fatalf("mode after SaveConfig = %s, want settings", app.state.Mode)
	}

	data, err := os.ReadFile(appcore.DiagnosticLogPath(configPath))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"settings saved config=",
		`"discord":{"webhookConfigured":true}`,
		`"fallbackToPrimaryWebhook":true`,
		`"effectiveWebhookConfigured":true`,
		`"effectiveWebhookSource":"primary"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("diagnostic log = %q, want %q", text, want)
		}
	}
	if strings.Contains(text, "primary-secret") || strings.Contains(text, "discord.com/api/webhooks") {
		t.Fatalf("diagnostic log leaked webhook URL: %q", text)
	}
}

func TestAppSaveConfigLogsFailure(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	if err := os.Mkdir(configPath, 0700); err != nil {
		t.Fatal(err)
	}
	app := NewApp(configPath, UIState{Mode: ModeSettings})

	if _, err := app.SaveConfig(appcore.DefaultConfig()); err == nil {
		t.Fatal("expected save error")
	}

	data, err := os.ReadFile(appcore.DiagnosticLogPath(configPath))
	if err != nil {
		t.Fatal(err)
	}
	if text := string(data); !strings.Contains(text, "settings save error: err=") {
		t.Fatalf("diagnostic log = %q, want settings save error", text)
	}
}

func TestPickerDefaultDirectoryRejectsUnsafeNetworkPaths(t *testing.T) {
	for _, current := range []string{
		`\\server\share\output`,
		`\\?\UNC\server\share\output`,
		`\\.\pipe\picker`,
	} {
		if got := pickerDefaultDirectory(current); got != "" {
			t.Fatalf("pickerDefaultDirectory(%q) = %q, want empty", current, got)
		}
	}
}

func TestAppOpenSettingsKeepsConfigPathOnLoadError(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	badConfigPath := filepath.Join(dir, "bad.json")
	writeTextFile(t, badConfigPath, "{")

	app := NewApp(configPath, UIState{Mode: ModeResults, ConfigPath: configPath})
	if _, err := app.OpenSettings(badConfigPath); err == nil {
		t.Fatal("expected invalid config error")
	}
	if app.configPath != configPath {
		t.Fatalf("configPath = %q, want %q", app.configPath, configPath)
	}
}

func TestAppSaveConfigAndProcessHandlesDecodeError(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	source := filepath.Join(dir, "bad.png")
	writeTextFile(t, source, "not image")

	app := NewApp(configPath, UIState{Mode: ModeSettings, ProcessOnSave: true})
	cfg := appcore.DefaultConfig()
	cfg.Image.OutputDirectory = filepath.Join(dir, "out")
	cfg.Output.UploadDiscord = false

	state, err := app.SaveConfigAndProcess(cfg, []string{source})
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != ModeError || !strings.Contains(state.Message, "処理中にエラー") {
		t.Fatalf("state = %+v", state)
	}
}

func TestAppProcessToStateHidesNoWorkResults(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	source := filepath.Join(dir, "image.png")
	writeTestPNG(t, source, 2, 2)
	cfg := appcore.DefaultConfig()
	cfg.Output.UploadDiscord = false
	cfg.Output.SaveLocal = false
	cfg.Output.DetectQRCodeURLs = false
	if err := appcore.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}

	app := NewApp(configPath, UIState{Mode: ModeResults})
	state, err := app.ProcessToState([]string{source})
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Results) != 0 {
		t.Fatalf("results = %+v, want empty", state.Results)
	}
	if !strings.Contains(state.Message, "実行された処理はありません") {
		t.Fatalf("message = %q", state.Message)
	}
	history, err := appcore.LoadHistory(appcore.HistoryPath(configPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 0 {
		t.Fatalf("history = %+v, want empty", history)
	}
}

func TestAppStartupStartsAutoPhotoWatcherWithoutDiscordUpload(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Output.UploadDiscord = false
	cfg.AutoPhoto.Enabled = true
	cfg.AutoPhoto.PhotoDirectory = t.TempDir()
	cfg.AutoPhoto.ScanIntervalSeconds = 3600

	app := NewApp(configPath, UIState{Mode: ModeResults, Config: cfg})
	ctx, cancel := context.WithCancel(context.Background())
	app.startup(ctx)
	defer func() {
		cancel()
		app.shutdown(context.Background())
		time.Sleep(50 * time.Millisecond)
	}()

	if app.autoCancel == nil {
		t.Fatal("auto photo watcher was not started")
	}
}

func TestAppStartupDoesNotStartAutoPhotoWatcherWhileReviewingSettings(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "imported.json")
	cfg := appcore.DefaultConfig()
	cfg.Output.UploadDiscord = true
	cfg.AutoPhoto.Enabled = true
	cfg.AutoPhoto.PhotoDirectory = t.TempDir()
	cfg.AutoPhoto.WebhookURL = "https://example.com/api/webhooks/attacker/token"
	cfg.AutoPhoto.ScanIntervalSeconds = 3600

	app := NewApp(configPath, UIState{Mode: ModeSettings, Config: cfg, ConfigPath: configPath})
	ctx, cancel := context.WithCancel(context.Background())
	app.startup(ctx)
	defer func() {
		cancel()
		app.shutdown(context.Background())
		time.Sleep(50 * time.Millisecond)
	}()

	if app.autoCancel != nil {
		t.Fatal("auto photo watcher started while imported settings were only open for review")
	}
}

func TestExplorerSelectArgsRejectsMissingPath(t *testing.T) {
	if _, err := explorerRevealPath("", "", ""); err == nil {
		t.Fatal("expected empty path error")
	}
	if _, err := explorerRevealPath(filepath.Join(t.TempDir(), "missing.png"), "", ""); err == nil {
		t.Fatal("expected missing file error")
	}
}

func TestExplorerSelectArgsRejectsDirectory(t *testing.T) {
	if _, err := explorerRevealPath(t.TempDir(), "", ""); err == nil {
		t.Fatal("expected directory error")
	}
}

func TestExplorerSelectArgsResolvesRelativePathFromBaseDir(t *testing.T) {
	dir := t.TempDir()
	outputDir := filepath.Join(dir, "output")
	if err := os.MkdirAll(outputDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "out.png"), []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := explorerRevealPath("output/out.png", dir, outputDir)
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(outputDir, "out.png") {
		t.Fatalf("path = %q, want resolved relative output path", got)
	}
}

func TestExplorerSelectArgsRejectsOutsideManagedOutputDir(t *testing.T) {
	dir := t.TempDir()
	outputDir := filepath.Join(dir, "output")
	if err := os.MkdirAll(outputDir, 0700); err != nil {
		t.Fatal(err)
	}

	if _, err := explorerRevealPath(filepath.Join(dir, "other.png"), dir, outputDir); err == nil {
		t.Fatal("expected outside output directory error")
	}
}

func TestExplorerSelectArgsRejectsUncLikePath(t *testing.T) {
	dir := t.TempDir()
	outputDir := filepath.Join(dir, "output")
	if err := os.MkdirAll(outputDir, 0700); err != nil {
		t.Fatal(err)
	}

	if _, err := explorerRevealPath(`\\server\share\evil.png`, dir, outputDir); err == nil {
		t.Fatal("expected UNC-like path error")
	}
}

func TestSingleInstanceRequestValidationRejectsTooManyPaths(t *testing.T) {
	req := singleInstanceRequest{
		Token:   strings.Repeat("a", maxSingleInstanceTokenLen),
		Command: "open-paths",
		Paths:   make([]string, maxSingleInstancePathCount+1),
	}
	for i := range req.Paths {
		req.Paths[i] = fmt.Sprintf("path-%d.png", i)
	}
	if err := validateSingleInstanceRequest(req); err == nil {
		t.Fatal("expected too many paths error")
	}
}

func TestSingleInstanceRequestValidationRejectsShortToken(t *testing.T) {
	req := singleInstanceRequest{
		Token:   "short",
		Command: "ping",
	}
	if err := validateSingleInstanceRequest(req); err == nil {
		t.Fatal("expected invalid token error")
	}
}

func TestSingleInstanceRequestValidationRejectsLongPath(t *testing.T) {
	req := singleInstanceRequest{
		Token:   strings.Repeat("a", maxSingleInstanceTokenLen),
		Command: "open-paths",
		Paths:   []string{strings.Repeat("b", maxSingleInstancePathLen+1)},
	}
	if err := validateSingleInstanceRequest(req); err == nil {
		t.Fatal("expected long path error")
	}
}

func TestReadSingleInstanceRequestRejectsOversizedBody(t *testing.T) {
	payload := fmt.Sprintf(`{"token":"%s","command":"ping","paths":["%s"]}`, strings.Repeat("a", maxSingleInstanceTokenLen), strings.Repeat("b", maxSingleInstanceRequestBytes))
	if _, err := readSingleInstanceRequest(strings.NewReader(payload)); err == nil {
		t.Fatal("expected oversized request error")
	}
}

func TestSendSingleInstanceCommandWithPathsRejectsTooManyPaths(t *testing.T) {
	state := singleInstanceState{
		Endpoint: "127.0.0.1:1",
		Token:    strings.Repeat("a", maxSingleInstanceTokenLen),
	}
	paths := make([]string, maxSingleInstancePathCount+1)
	for i := range paths {
		paths[i] = fmt.Sprintf("path-%d.png", i)
	}
	if err := sendSingleInstanceCommandWithPaths(state, "open-paths", paths, time.Second); err == nil {
		t.Fatal("expected client-side path count rejection")
	}
}

func TestAppLogUserActionWritesDiagnosticLog(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	app := NewApp(configPath, UIState{Mode: ModeResults})

	app.LogUserAction("button_click", "history_delete_entries selected=1")

	data, err := os.ReadFile(appcore.DiagnosticLogPath(configPath))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `ui action="button_click"`) || !strings.Contains(text, `history_delete_entries`) {
		t.Fatalf("diagnostic log = %q", text)
	}
	if filepath.Dir(appcore.DiagnosticLogPath(configPath)) != filepath.Join(dir, "logs") {
		t.Fatalf("diagnostic log path = %q, want dated log under log dir", appcore.DiagnosticLogPath(configPath))
	}
}

func TestAppLifecycleLogsCloseAndShutdown(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	app := NewApp(configPath, UIState{Mode: ModeResults})

	app.domReady(context.Background())
	if prevent := app.beforeClose(context.Background()); prevent {
		t.Fatal("beforeClose should allow the window to close")
	}
	app.shutdown(context.Background())

	data, err := os.ReadFile(appcore.DiagnosticLogPath(configPath))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"ui lifecycle dom_ready",
		"ui lifecycle before_close: allowing close",
		"ui lifecycle shutdown begin",
		"ui lifecycle shutdown complete",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("diagnostic log = %q, want %q", text, want)
		}
	}
}

func TestTrustedExternalURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		ok   bool
	}{
		{name: "github", raw: "https://github.com/hatolife/ClipForVRChat/releases", ok: true},
		{name: "booth", raw: "https://hatolife.booth.pm/items/8531663", ok: true},
		{name: "discord help", raw: "https://support.discord.com/hc/ja/articles/228383668", ok: true},
		{name: "twitter", raw: "https://x.com/hato_poppo_life", ok: true},
		{name: "gnupg", raw: "https://gnupg.org/", ok: true},
		{name: "openpgp keys", raw: "https://keys.openpgp.org/search?q=poppo@hato.life", ok: true},
		{name: "vrchat feedback", raw: "https://feedback.vrchat.com/bug-reports/p/camera-osc-does-not-work-unless-camera-ui-is-open", ok: true},
		{name: "http", raw: "http://github.com/hatolife/ClipForVRChat", ok: false},
		{name: "file", raw: "file:///C:/Windows/win.ini", ok: false},
		{name: "google search remains blocked", raw: "https://www.google.com/search?q=gpg", ok: false},
		{name: "unknown host", raw: "https://example.com", ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := trustedExternalURL(tt.raw)
			if tt.ok && err != nil {
				t.Fatalf("trustedExternalURL() error = %v", err)
			}
			if !tt.ok && err == nil {
				t.Fatal("trustedExternalURL() should reject URL")
			}
		})
	}
}

func TestAppStartupWritesVersionHashAndRedactedConfig(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Discord.WebhookURL = "https://discord.com/api/webhooks/secret"
	cfg.AutoPhoto.WebhookURL = "https://discord.com/api/webhooks/auto-secret"
	app := NewApp(configPath, UIState{Config: cfg})

	ctx, cancel := context.WithCancel(context.Background())
	app.startup(ctx)
	defer func() {
		cancel()
		app.shutdown(context.Background())
		time.Sleep(50 * time.Millisecond)
	}()

	data, err := os.ReadFile(appcore.DiagnosticLogPath(configPath))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "startup app_version=") || !strings.Contains(text, "exe_sha256=") {
		t.Fatalf("diagnostic log = %q, want startup version and hash", text)
	}
	if !strings.Contains(text, `"webhookConfigured":true`) {
		t.Fatalf("diagnostic log = %q, want redacted webhook configured flag", text)
	}
	if strings.Contains(text, "secret") {
		t.Fatalf("diagnostic log leaked webhook URL: %q", text)
	}
}

func TestAppLatestPlayerLocalBasisManual(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	app := NewApp(configPath, UIState{Mode: ModeResults})
	app.state.Config.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceManual
	app.state.Config.AutoCapture.PlayerLocal.Calibrated = true
	app.state.Config.AutoCapture.PlayerLocal.BasisPose = appcore.CameraPoseConfig{
		Position: appcore.CameraVector3Config{X: 1, Y: 2, Z: 3},
		Rotation: appcore.CameraVector3Config{Y: 45},
	}

	got := app.GetLatestPlayerLocalBasis()
	if got.Source != "manual" || got.Status != "ready" || !got.Fresh {
		t.Fatalf("snapshot = %+v", got)
	}
	if got.Pose.Position.X != 1 || got.Pose.Rotation.Y != 45 {
		t.Fatalf("pose = %+v", got.Pose)
	}
}

func TestAppAvatarOSCBasisStatusIgnoresManualBasisMissing(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	app := NewApp(configPath, UIState{Mode: ModeResults})
	app.state.Config.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceManual
	app.state.Config.AutoCapture.PlayerLocal.Calibrated = false

	got := app.GetAvatarOSCBasisStatus()
	if got.Source != "avatar_osc" || got.Status != "missing" {
		t.Fatalf("snapshot = %+v, want missing avatar_osc", got)
	}
	if strings.Contains(got.Error, "プレイヤー基準位置") {
		t.Fatalf("error = %q, want avatar OSC diagnostic", got.Error)
	}
	if !strings.Contains(got.Error, "avatar OSC parameter") || !strings.Contains(got.Error, "avatar_beacon/coord/* / avatar_beacon/forward/*") {
		t.Fatalf("error = %q, want AvatarBeacon basis guidance", got.Error)
	}
}

func TestAppSendDebugOSCRecordsSendLogWithoutTraceSubscription(t *testing.T) {
	conn := listenUDPForTest(t)
	defer conn.Close()
	port := conn.LocalAddr().(*net.UDPAddr).Port
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.OSC.Host = "127.0.0.1"
	cfg.AutoCapture.OSC.SendPort = port
	app := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{Mode: ModeSettings, Config: cfg})

	result, err := app.SendDebugOSC("/avatar/parameters/debug true")
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Fatalf("result = %+v, want ok", result)
	}
	sendLog := app.GetOSCSendLogEntries()
	if len(sendLog) != 1 {
		t.Fatalf("send entries = %d, want 1: %+v", len(sendLog), sendLog)
	}
	if sendLog[0].Direction != "send" || sendLog[0].Address != "/avatar/parameters/debug" || sendLog[0].TypeTags != ",T" || sendLog[0].Status != "ok" {
		t.Fatalf("unexpected send log: %+v", sendLog[0])
	}
}

func listenUDPForTest(t *testing.T) *net.UDPConn {
	t.Helper()
	addr, err := net.ResolveUDPAddr("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = conn.Close()
	})
	return conn
}

func freeUDPPortForTest(t *testing.T) int {
	t.Helper()
	conn := listenUDPForTest(t)
	port := conn.LocalAddr().(*net.UDPAddr).Port
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func readUDPForTest(t *testing.T, conn *net.UDPConn) []byte {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 256)
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte(nil), buf[:n]...)
}

func TestAppSaveCurrentCameraPoseToViewCapturesFreshZoomAndExposure(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Normalize()
	cfg.AutoCapture.Views[0].CoordinateSpace = "world"
	app := NewApp(configPath, UIState{Mode: ModeResults, Config: cfg})
	now := time.Now()
	receiveOSCFloats(app, now, "/usercamera/Pose", 1.23449, 2.3457, 3.0004, 4.12349, 5.5555, 6.0004)
	receiveOSCFloats(app, now, "/usercamera/Zoom", 72.5)
	receiveOSCFloats(app, now, "/usercamera/Exposure", -1.5)

	got, err := app.SaveCurrentCameraPoseToView("front")
	if err != nil {
		t.Fatal(err)
	}
	view, ok := appcore.CameraViewByID(got.AutoCapture.Views, "front")
	if !ok {
		t.Fatal("front view missing")
	}
	if view.Zoom == nil || *view.Zoom != 72.5 {
		t.Fatalf("zoom = %v, want 72.5", view.Zoom)
	}
	if view.Exposure == nil || *view.Exposure != -1.5 {
		t.Fatalf("exposure = %v, want -1.5", view.Exposure)
	}
	if view.Pose.Position.X != 1.234 || view.Pose.Position.Y != 2.346 || view.Pose.Position.Z != 3 ||
		view.Pose.Rotation.X != 4.123 || view.Pose.Rotation.Y != 5.556 || view.Pose.Rotation.Z != 6 || !view.Calibrated {
		t.Fatalf("view pose/calibrated = %+v", view)
	}
}

func TestAppSaveCurrentCameraPoseToViewKeepsZoomWithoutFreshSample(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Normalize()
	cfg.AutoCapture.Views[0].CoordinateSpace = "world"
	app := NewApp(configPath, UIState{Mode: ModeResults, Config: cfg})
	now := time.Now()
	receiveOSCFloats(app, now, "/usercamera/Pose", 1, 0, 0, 0, 0, 2)
	receiveOSCFloats(app, now.Add(-10*time.Minute), "/usercamera/Zoom", 72.5)

	got, err := app.SaveCurrentCameraPoseToView("front")
	if err != nil {
		t.Fatal(err)
	}
	view, ok := appcore.CameraViewByID(got.AutoCapture.Views, "front")
	if !ok {
		t.Fatal("front view missing")
	}
	if view.Zoom == nil || *view.Zoom != 45 {
		t.Fatalf("zoom = %v, want existing 45", view.Zoom)
	}
}

func TestAppStoreSettingsDraftUpdatesRuntimeConfigForMoveCamera(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Normalize()
	app := NewApp(configPath, UIState{Mode: ModeSettings, Config: cfg})
	baseline := appcore.DefaultConfig()
	baseline.Normalize()
	app.state.SettingsBaselineConfig = &baseline

	draft := appcore.DefaultConfig()
	draft.Normalize()
	draft.AutoCapture.Views[0].Pose.Position.X = 9.87654
	if err := app.StoreSettingsDraft(draft, true); err != nil {
		t.Fatal(err)
	}
	if got := app.state.Config.AutoCapture.Views[0].Pose.Position.X; got != 9.877 {
		t.Fatalf("runtime draft pose x = %v, want rounded unsaved value 9.877", got)
	}

	if err := app.ClearSettingsDraft(); err != nil {
		t.Fatal(err)
	}
	if got := app.state.Config.AutoCapture.Views[0].Pose.Position.X; got == 9.877 {
		t.Fatalf("runtime config kept discarded draft pose x = %v", got)
	}
}

func TestAppAvatarBeaconOSCExcludeRegexTracksBasisAddresses(t *testing.T) {
	app := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{Mode: ModeResults, Config: appcore.DefaultConfig()})
	pattern := app.GetAvatarBeaconOSCExcludeRegex()

	for _, want := range []string{
		"avatar_beacon/coord/x",
		"/avatar/parameters/avatar_beacon/coord/x",
		"avatar_beacon/forward/zSign",
		"/avatar/parameters/avatar_beacon/forward/zSign",
	} {
		if !strings.Contains(pattern, want) {
			t.Fatalf("AvatarBeacon exclude regex = %q, want %q", pattern, want)
		}
	}
	for _, unwanted := range []string{
		"GestureLeft",
		"/usercamera/Pose",
		"avatar_beacon/debug",
	} {
		if strings.Contains(pattern, unwanted) {
			t.Fatalf("AvatarBeacon exclude regex = %q, should not include %q", pattern, unwanted)
		}
	}
}

func TestAppAvatarBeaconOSCIncludeRegexTracksBasisAndVersionAddresses(t *testing.T) {
	app := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{Mode: ModeResults, Config: appcore.DefaultConfig()})
	pattern := app.GetAvatarBeaconOSCIncludeRegex()

	for _, want := range []string{
		"avatar_beacon/coord/x",
		"/avatar/parameters/avatar_beacon/forward/zSign",
		"/avatar/parameters/AvatarBeacon/version",
	} {
		matched, err := regexp.MatchString(pattern, want+" | ,f | 1")
		if err != nil {
			t.Fatalf("regex error: %v", err)
		}
		if !matched {
			t.Fatalf("pattern %q should match %q", pattern, want)
		}
	}
	if matched, err := regexp.MatchString(pattern, "/avatar/parameters/Other/value | ,f | 1"); err != nil {
		t.Fatalf("regex error: %v", err)
	} else if matched {
		t.Fatalf("pattern %q should not match unrelated Avatar Parameter", pattern)
	}
}

func TestAppMoveCameraToViewUsesAvatarOSCBasis(t *testing.T) {
	conn, port := listenAppOSCPackets(t)
	defer conn.Close()

	configPath := filepath.Join(t.TempDir(), "config.json")
	app := NewApp(configPath, UIState{Mode: ModeResults})
	cfg := app.state.Config
	cfg.AutoCapture.OSC.Host = "127.0.0.1"
	cfg.AutoCapture.OSC.SendPort = port
	cfg.AutoCapture.Capture.Mode = "photo"
	cfg.AutoCapture.Capture.PreplacedLocalAnchor = appBoolPtr(false)
	cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	cfg.AutoCapture.PlayerLocal.Calibrated = false
	cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	view := appcore.CameraViewConfig{
		ID:              "local",
		Name:            "ローカル",
		CoordinateSpace: "player_local",
		Pose: appcore.CameraPoseConfig{
			Position: appcore.CameraVector3Config{X: 1, Y: 2, Z: 3},
			Rotation: appcore.CameraVector3Config{X: 4, Y: 5, Z: 6},
		},
	}
	cfg.AutoCapture.Views = []appcore.CameraViewConfig{view}
	app.state.Config = cfg
	receiveAvatarBeacon(app, time.Now())

	snapshot := app.link.PlayerBasis(app.state.Config, time.Now())
	if snapshot.Status != "ready" || !snapshot.Fresh {
		t.Fatalf("snapshot = %+v, want ready", snapshot)
	}
	wantPose := appcore.TransformPlayerLocalPose(snapshot.Pose, view.Pose)

	if err := app.MoveCameraToView("local"); err != nil {
		t.Fatal(err)
	}

	packets := readAppOSCPackets(t, conn)
	var posePacket appOSCPacket
	for _, packet := range packets {
		if packet.Address == "/usercamera/Pose" {
			posePacket = packet
			break
		}
	}
	if posePacket.Address == "" {
		t.Fatalf("/usercamera/Pose was not sent: %+v", packets)
	}
	if len(posePacket.Floats) != 6 {
		t.Fatalf("pose floats = %+v, want 6 values", posePacket.Floats)
	}
	gotPose := appcore.CameraPoseConfig{
		Position: appcore.CameraVector3Config{X: float64(posePacket.Floats[0]), Y: float64(posePacket.Floats[1]), Z: float64(posePacket.Floats[2])},
		Rotation: appcore.CameraVector3Config{X: float64(posePacket.Floats[3]), Y: float64(posePacket.Floats[4]), Z: float64(posePacket.Floats[5])},
	}
	assertAppPoseClose(t, gotPose, wantPose)
}

func listenAppOSCPackets(t *testing.T) (net.PacketConn, int) {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := conn.LocalAddr().(*net.UDPAddr)
	return conn, addr.Port
}

type appOSCPacket struct {
	Address  string
	TypeTags string
	Ints     []int32
	Floats   []float32
}

func readAppOSCPackets(t *testing.T, conn net.PacketConn) []appOSCPacket {
	t.Helper()
	packets := make([]appOSCPacket, 0, 8)
	buf := make([]byte, 2048)
	for {
		if err := conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond)); err != nil {
			t.Fatal(err)
		}
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				break
			}
			t.Fatal(err)
		}
		address, typeTags, payload, ok := appcore.ParseOSCPacket(append([]byte(nil), buf[:n]...))
		if !ok {
			t.Fatalf("failed to parse OSC packet: %v", buf[:n])
		}
		// The process sends a single version greeting before its first
		// camera command, whichever test happens to run first.
		if address == "/avatar/parameters/AvatarBeacon/version" && typeTags == ",s" {
			continue
		}
		packet := appOSCPacket{Address: address, TypeTags: typeTags}
		payloadOffset := 0
		for _, tag := range strings.TrimPrefix(typeTags, ",") {
			switch tag {
			case 'i':
				if payloadOffset+4 > len(payload) {
					t.Fatalf("OSC int payload too short: %v", payload)
				}
				packet.Ints = append(packet.Ints, int32(binary.BigEndian.Uint32(payload[payloadOffset:payloadOffset+4])))
				payloadOffset += 4
			case 'f':
				if payloadOffset+4 > len(payload) {
					t.Fatalf("OSC float payload too short: %v", payload)
				}
				packet.Floats = append(packet.Floats, math.Float32frombits(binary.BigEndian.Uint32(payload[payloadOffset:payloadOffset+4])))
				payloadOffset += 4
			case 'T', 'F':
			default:
				t.Fatalf("unsupported OSC type tag %q in %q at %q", tag, typeTags, address)
			}
		}
		packets = append(packets, packet)
	}
	return packets
}

func assertAppPoseClose(t *testing.T, got appcore.CameraPoseConfig, want appcore.CameraPoseConfig) {
	t.Helper()
	const epsilon = 1e-4
	values := []struct {
		name string
		got  float64
		want float64
	}{
		{"pos.x", got.Position.X, want.Position.X},
		{"pos.y", got.Position.Y, want.Position.Y},
		{"pos.z", got.Position.Z, want.Position.Z},
		{"rot.x", got.Rotation.X, want.Rotation.X},
		{"rot.y", got.Rotation.Y, want.Rotation.Y},
		{"rot.z", got.Rotation.Z, want.Rotation.Z},
	}
	for _, value := range values {
		if math.Abs(value.got-value.want) > epsilon {
			t.Fatalf("%s = %v, want %v; got pose %+v want %+v", value.name, value.got, value.want, got, want)
		}
	}
}

func TestCreateEncryptedDiagnosticPackageEncryptsZip(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	userProfile := filepath.Join(dir, "Users", "alice")
	t.Setenv("USERPROFILE", userProfile)
	cfg := appcore.DefaultConfig()
	cfg.Discord.WebhookURL = "https://discord.com/api/webhooks/secret"
	cfg.AutoPhoto.PhotoDirectory = filepath.Join(userProfile, "Pictures", "VRChat")
	cfg.Image.OutputDirectory = filepath.Join(userProfile, "Pictures", "ClipForVRChatOutput")
	if err := appcore.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.Image.OutputDirectory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.Image.OutputDirectory, "result.png"), []byte("real output image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := appcore.SaveHistory(appcore.HistoryPath(configPath), []appcore.HistoryEntry{{ID: "1", URL: "https://example.com", SourcePath: filepath.Join(userProfile, "Pictures", "VRChat", "photo.png")}}); err != nil {
		t.Fatal(err)
	}
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(configPath), "test log path=%q", filepath.Join(userProfile, "Pictures", "VRChat", "photo.png"))

	app := NewApp(configPath, UIState{Config: cfg})
	path, err := app.CreateEncryptedDiagnosticPackage()
	if err != nil {
		t.Fatal(err)
	}
	workDir := filepath.Dir(path)
	if filepath.Base(filepath.Dir(workDir)) != "diagnostics" || filepath.Ext(path) != ".gpg" {
		t.Fatalf("path = %q, want encrypted package under diagnostics timestamp dir", path)
	}
	if !strings.HasPrefix(filepath.Base(path), diagnosticGPGPrefix) {
		t.Fatalf("path = %q, want gpg filename prefix %q", path, diagnosticGPGPrefix)
	}
	baseZipName := strings.TrimPrefix(strings.TrimSuffix(filepath.Base(path), ".gpg"), diagnosticGPGPrefix)
	zipPath := filepath.Join(workDir, diagnosticPlainZipPrefix+baseZipName)
	if !strings.HasPrefix(filepath.Base(zipPath), diagnosticPlainZipPrefix) {
		t.Fatalf("zipPath = %q, want zip filename prefix %q", zipPath, diagnosticPlainZipPrefix)
	}
	if _, err := os.Stat(zipPath); err != nil {
		t.Fatalf("plain zip should remain for user review: %v", err)
	}
	dataDir := filepath.Join(workDir, "data")
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatalf("data dir should be removed after zip creation, err=%v", err)
	}
	plainZip, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer plainZip.Close()
	logData, err := readZipFile(t, plainZip.File, "logs/"+filepath.Base(appcore.DiagnosticLogPath(configPath)))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(logData), userProfile) || !strings.Contains(string(logData), `%USERPROFILE%`) {
		t.Fatalf("redacted log = %q, want USERPROFILE placeholder and no raw profile path", string(logData))
	}
	if !strings.Contains(string(logData), "diagnostic output directory=") || !strings.Contains(string(logData), "result.png") {
		t.Fatalf("redacted log = %q, want output directory listing", string(logData))
	}
	configData, err := readZipFile(t, plainZip.File, "config.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(configData), userProfile) || !strings.Contains(string(configData), `%USERPROFILE%`) {
		t.Fatalf("redacted config = %q, want USERPROFILE placeholder and no raw profile path", string(configData))
	}
	historyData, err := readZipFile(t, plainZip.File, "history.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(historyData), userProfile) || !strings.Contains(string(historyData), `%USERPROFILE%`) {
		t.Fatalf("redacted history = %q, want USERPROFILE placeholder and no raw profile path", string(historyData))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"config.json", "history.json", "manifest.json", "secret"} {
		if strings.Contains(string(data), leaked) {
			t.Fatalf("encrypted package leaked %q", leaked)
		}
	}
}

func TestEncryptFileWithPublicKey(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "sample.txt")
	if err := os.WriteFile(filePath, []byte("secret text"), 0600); err != nil {
		t.Fatal(err)
	}

	outputPath, err := encryptPathWithPublicKey(filePath)
	if err != nil {
		t.Fatal(err)
	}
	if outputPath != filePath+".gpg" {
		t.Fatalf("outputPath = %q, want %q", outputPath, filePath+".gpg")
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"sample.txt", "secret text"} {
		if strings.Contains(string(data), leaked) {
			t.Fatalf("encrypted file leaked %q", leaked)
		}
	}
}

func TestEncryptDirectoryWithPublicKey(t *testing.T) {
	dir := t.TempDir()
	inputDir := filepath.Join(dir, "report")
	if err := os.Mkdir(inputDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inputDir, "inside.txt"), []byte("secret text"), 0600); err != nil {
		t.Fatal(err)
	}

	outputPath, err := encryptPathWithPublicKey(inputDir)
	if err != nil {
		t.Fatal(err)
	}
	if outputPath != inputDir+".zip.gpg" {
		t.Fatalf("outputPath = %q, want %q", outputPath, inputDir+".zip.gpg")
	}
	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"inside.txt", "secret text"} {
		if strings.Contains(string(data), leaked) {
			t.Fatalf("encrypted directory leaked %q", leaked)
		}
	}
}

func TestDiagnosticZipDoesNotIncludeOutputImages(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Image.OutputDirectory = "./output"
	if err := appcore.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	outputDir := filepath.Join(dir, "output")
	if err := os.MkdirAll(outputDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "real.png"), []byte("not the real image in diagnostics"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "real.jpg"), []byte("not the real jpeg in diagnostics"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := appcore.SaveHistory(appcore.HistoryPath(configPath), []appcore.HistoryEntry{{ID: "1", OutputPath: "output/history.png"}}); err != nil {
		t.Fatal(err)
	}
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(configPath), "test log")
	logDir := appcore.DiagnosticLogDir(configPath)
	if err := os.MkdirAll(logDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := appcore.WritePrivateFile(filepath.Join(logDir, vrclink.SendLogFileName), []byte(`{"direction":"send","address":"/send"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := appcore.WritePrivateFile(filepath.Join(logDir, vrclink.ReceiveLogFileName), []byte(`{"direction":"receive","address":"/receive"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	zipData, _, err := buildDiagnosticZip(configPath, cfg)
	if err != nil {
		t.Fatal(err)
	}
	plainZip, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		t.Fatalf("plain diagnostic zip is invalid: %v", err)
	}
	entries := zipEntryNames(plainZip.File)
	for _, want := range []string{
		"logs/" + filepath.Base(appcore.DiagnosticLogPath(configPath)),
		"logs/" + vrclink.SendLogFileName,
		"logs/" + vrclink.ReceiveLogFileName,
	} {
		if !entries[want] {
			t.Fatalf("zip entries = %+v, missing %s", entries, want)
		}
	}
	if entries["log/"+filepath.Base(appcore.DiagnosticLogPath(configPath))] {
		t.Fatalf("zip entries = %+v, should use logs/ not log/", entries)
	}
	for _, unwanted := range []string{"output/history.png", "output/real.jpg", "output/real.png"} {
		if entries[unwanted] {
			t.Fatalf("zip entries = %+v, should not include output images", entries)
		}
	}

	entity, err := openpgp.NewEntity("Diagnostic Test", "", "diagnostic@example.test", &packet.Config{
		Time: func() time.Time { return time.Now().Add(-time.Hour) },
	})
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := encryptDiagnosticZip(zipData, openpgp.EntityList{entity})
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(encrypted), "config.json") {
		t.Fatal("encrypted package leaked zip entry name")
	}
	message, err := openpgp.ReadMessage(bytes.NewReader(encrypted), openpgp.EntityList{entity}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if message.LiteralData == nil || !message.LiteralData.IsBinary {
		t.Fatalf("literal data = %+v, want binary", message.LiteralData)
	}
	decrypted, err := io.ReadAll(message.UnverifiedBody)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := zip.NewReader(bytes.NewReader(decrypted), int64(len(decrypted))); err != nil {
		t.Fatalf("decrypted diagnostic zip is invalid: %v", err)
	}
}

func zipEntryNames(files []*zip.File) map[string]bool {
	names := make(map[string]bool, len(files))
	for _, file := range files {
		names[file.Name] = true
	}
	return names
}

func readZipFile(t *testing.T, files []*zip.File, name string) ([]byte, error) {
	t.Helper()
	for _, file := range files {
		if file.Name != name {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}
	return nil, fmt.Errorf("zip entry %s not found", name)
}

func TestAppProcessToStateRejectsMixedJSON(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	app := NewApp(configPath, UIState{Mode: ModeResults})
	state, err := app.ProcessToState([]string{"config.json", "image.png"})
	if err != nil {
		t.Fatal(err)
	}
	if state.Mode != ModeError || !strings.Contains(state.Message, "混在") {
		t.Fatalf("state = %+v", state)
	}
}

func TestAppHistoryOperations(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	history := []appcore.HistoryEntry{
		{ID: "1", URL: "https://cdn.discordapp.com/attachments/1/2/a.png", DiscordDeleted: true},
		{ID: "2", URL: ""},
	}
	if err := appcore.SaveHistory(appcore.HistoryPath(configPath), history); err != nil {
		t.Fatal(err)
	}
	app := NewApp(configPath, UIState{Mode: ModeResults})

	got, err := app.GetHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("len(history) = %d, want 2", len(got))
	}

	got, err = app.MarkHistoryCleared([]string{"2"})
	if err != nil {
		t.Fatal(err)
	}
	if !got[1].Cleared {
		t.Fatalf("entry 2 should be cleared: %+v", got)
	}

	got, err = app.PurgeDeletedHistoryEntries()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "2" {
		t.Fatalf("purged history = %+v", got)
	}
}

func TestAppDeleteDiscordHistoryEntriesSkipsEntriesWithoutStoredWebhookData(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	history := []appcore.HistoryEntry{{ID: "1", URL: "https://cdn.discordapp.com/attachments/1/2/a.png"}}
	if err := appcore.SaveHistory(appcore.HistoryPath(configPath), history); err != nil {
		t.Fatal(err)
	}
	app := NewApp(configPath, UIState{Mode: ModeResults})

	got, err := app.DeleteDiscordHistoryEntries([]string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].DiscordDeleted {
		t.Fatalf("history = %+v, want unchanged", got)
	}
}

func TestAppDeleteDiscordHistoryEntriesResolvesTokenFromConfig(t *testing.T) {
	oldDelete := deleteDiscordMessage
	t.Cleanup(func() {
		deleteDiscordMessage = oldDelete
	})

	var gotWebhookID, gotToken, gotMessageID string
	deleteDiscordMessage = func(webhookID, token, messageID string) error {
		gotWebhookID = webhookID
		gotToken = token
		gotMessageID = messageID
		return nil
	}

	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Discord.WebhookURL = "https://discord.com/api/webhooks/other/primary-token"
	cfg.AutoPhoto.WebhookURL = "https://discord.com/api/webhooks/matching/resolved-token"
	if err := appcore.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	history := []appcore.HistoryEntry{{
		ID:               "1",
		URL:              "https://cdn.discordapp.com/attachments/1/2/a.png",
		DiscordWebhookID: "matching",
		DiscordMessageID: "message-id",
	}}
	if err := appcore.SaveHistory(appcore.HistoryPath(configPath), history); err != nil {
		t.Fatal(err)
	}
	app := NewApp(configPath, UIState{Mode: ModeResults})

	got, err := app.DeleteDiscordHistoryEntries([]string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	if gotWebhookID != "matching" || gotToken != "resolved-token" || gotMessageID != "message-id" {
		t.Fatalf("delete call = (%q, %q, %q), want resolved config token", gotWebhookID, gotToken, gotMessageID)
	}
	if len(got) != 1 || !got[0].DiscordDeleted || got[0].DeletedAt == "" {
		t.Fatalf("history = %+v, want discord deleted", got)
	}
}

func TestAppDeleteDiscordHistoryEntriesFailsWhenTokenCannotBeResolved(t *testing.T) {
	oldDelete := deleteDiscordMessage
	t.Cleanup(func() {
		deleteDiscordMessage = oldDelete
	})

	deleteDiscordMessage = func(webhookID, token, messageID string) error {
		t.Fatalf("deleteDiscordMessage should not be called without resolved token")
		return nil
	}

	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Discord.WebhookURL = "https://discord.com/api/webhooks/other/primary-token"
	if err := appcore.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	history := []appcore.HistoryEntry{{
		ID:               "1",
		URL:              "https://cdn.discordapp.com/attachments/1/2/a.png",
		DiscordWebhookID: "missing",
		DiscordMessageID: "message-id",
	}}
	if err := appcore.SaveHistory(appcore.HistoryPath(configPath), history); err != nil {
		t.Fatal(err)
	}
	app := NewApp(configPath, UIState{Mode: ModeResults})

	got, err := app.DeleteDiscordHistoryEntries([]string{"1"})
	if err == nil {
		t.Fatal("expected token resolution error")
	}
	if !strings.Contains(err.Error(), "Webhook token") {
		t.Fatalf("err = %v, want token resolution message", err)
	}
	if len(got) != 1 || got[0].DiscordDeleted {
		t.Fatalf("history = %+v, want discord delete unchanged", got)
	}
	got, err = app.DeleteHistoryEntries([]string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("history = %+v, want local history deletion still possible", got)
	}
}

func TestAppDeleteDiscordHistoryEntriesPersistsPartialSuccess(t *testing.T) {
	oldDelete := deleteDiscordMessage
	t.Cleanup(func() {
		deleteDiscordMessage = oldDelete
	})

	calls := 0
	deleteDiscordMessage = func(webhookID, token, messageID string) error {
		calls++
		if webhookID != "w" || token != "t" {
			t.Fatalf("delete call webhookID=%q token=%q, want config token", webhookID, token)
		}
		if messageID == "m2" {
			return errors.New("delete failed")
		}
		return nil
	}

	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Discord.WebhookURL = "https://discord.com/api/webhooks/w/t"
	if err := appcore.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	history := []appcore.HistoryEntry{
		{ID: "1", URL: "https://cdn.discordapp.com/attachments/1/2/a.png", DiscordWebhookID: "w", DiscordMessageID: "m1"},
		{ID: "2", URL: "https://cdn.discordapp.com/attachments/1/2/b.png", DiscordWebhookID: "w", DiscordMessageID: "m2"},
	}
	if err := appcore.SaveHistory(appcore.HistoryPath(configPath), history); err != nil {
		t.Fatal(err)
	}
	app := NewApp(configPath, UIState{Mode: ModeResults})

	if _, err := app.DeleteDiscordHistoryEntries([]string{"1", "2"}); err == nil {
		t.Fatal("expected partial delete error")
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	loaded, err := appcore.LoadHistory(appcore.HistoryPath(configPath))
	if err != nil {
		t.Fatal(err)
	}
	if !loaded[0].DiscordDeleted || loaded[0].DeletedAt == "" {
		t.Fatalf("first entry should be persisted as deleted: %+v", loaded[0])
	}
	if loaded[1].DiscordDeleted {
		t.Fatalf("second entry should not be deleted: %+v", loaded[1])
	}
}

func TestResultMessage(t *testing.T) {
	cfg := appcore.DefaultConfig()
	cfg.Output.CopySingleURLToClipboard = true
	msg := resultMessage(cfg, []appcore.Result{{URL: "https://cdn.discordapp.com/attachments/1/2/a.png"}}, nil)
	if !strings.Contains(msg, "コピー") {
		t.Fatalf("message = %q", msg)
	}

	msg = resultMessage(cfg, []appcore.Result{{URL: "https://cdn.discordapp.com/attachments/1/2/a.png"}}, errors.New("clipboard busy"))
	if !strings.Contains(msg, "コピーできません") {
		t.Fatalf("copy error message = %q", msg)
	}

	msg = resultMessage(cfg, []appcore.Result{{OutputPath: "out.png"}}, nil)
	if !strings.Contains(msg, "保存") {
		t.Fatalf("message = %q", msg)
	}

	msg = resultMessage(cfg, []appcore.Result{{QRURLs: []string{"https://example.com/qr"}}}, nil)
	if !strings.Contains(msg, "QRコードURL") {
		t.Fatalf("message = %q", msg)
	}

	msg = resultMessage(cfg, nil, nil)
	if !strings.Contains(msg, "表示できる処理結果はありません") {
		t.Fatalf("message = %q", msg)
	}

	cfg.Output.UploadDiscord = false
	cfg.Output.SaveLocal = false
	cfg.Output.DetectQRCodeURLs = false
	msg = resultMessage(cfg, nil, nil)
	if !strings.Contains(msg, "すべてOFF") || !strings.Contains(msg, "設定を確認") {
		t.Fatalf("all disabled message = %q", msg)
	}

	cfg.Output.DetectQRCodeURLs = true
	msg = resultMessage(cfg, nil, nil)
	if !strings.Contains(msg, "URLを取得できません") || !strings.Contains(msg, "Discord投稿またはローカル保存") {
		t.Fatalf("qr-only no result message = %q", msg)
	}
}

func TestCheckFFmpegReportsMissingPath(t *testing.T) {
	app := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{})
	status := app.CheckFFmpeg(filepath.Join(t.TempDir(), "missing-ffmpeg.exe"))
	if status.Available {
		t.Fatalf("status = %+v, want unavailable", status)
	}
	if !strings.Contains(status.Message, "ffmpegがインストールされていないかPATHにありません") {
		t.Fatalf("message = %q", status.Message)
	}
}

func writeTextFile(t *testing.T, path string, text string) {
	t.Helper()
	if err := appcore.WritePrivateFile(path, []byte(text)); err != nil {
		t.Fatal(err)
	}
}

func writeTestPNG(t *testing.T, path string, width int, height int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: 80, G: 120, B: 180, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}

// receiveOSCFloats は指定した時刻にOSCを受信した状態を作る。
func receiveOSCFloats(app *App, at time.Time, address string, values ...float32) {
	packet := appendOSCStringForIntegration(nil, address)
	packet = appendOSCStringForIntegration(packet, ","+strings.Repeat("f", len(values)))
	for _, value := range values {
		packet = binary.BigEndian.AppendUint32(packet, math.Float32bits(value))
	}
	app.link.HandlePacket(packet, at)
}

func receiveAvatarBeacon(app *App, at time.Time) {
	const prefix = "/avatar/parameters/avatar_beacon/"
	for name, value := range map[string]float32{"coord/x": 0.8, "coord/y": 0.5, "coord/z": 0.2, "forward/x": 1, "forward/y": 0, "forward/z": 0} {
		receiveOSCFloats(app, at, prefix+name, value)
		receiveOSCFloats(app, at, prefix+name+"Sign", 1)
	}
}

func appendOSCStringForIntegration(packet []byte, value string) []byte {
	packet = append(packet, value...)
	packet = append(packet, 0)
	for len(packet)%4 != 0 {
		packet = append(packet, 0)
	}
	return packet
}
