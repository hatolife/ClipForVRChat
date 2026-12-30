package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

var errDesktopNotReady = errors.New("ウィンドウの準備ができていません。")

// desktop はアプリが使うウィンドウの操作を表す。画面の実装を知らずに使えるようにする。
type desktop interface {
	Emit(name string, data any)
	Activate()
	Quit()
	OpenURL(url string)
	ChooseDirectory(title string, directory string) (string, error)
	ChooseImage() (string, error)
	FitInitialSize()
	SetMini(enabled bool)
}

// attachDesktop は画面の準備ができた後の操作先を設定する。画面がない場合は呼ばない。
func (a *App) attachDesktop(target desktop) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.desktop = target
}

// emit は画面へ出来事を知らせる。画面がなければ何もしない。
func (a *App) emit(name string, data any) {
	if a.desktop != nil {
		a.desktop.Emit(name, data)
	}
}

// instanceDesktop は別の起動から届いた依頼を記録し、操作できる画面を返す。
func (a *App) instanceDesktop(format string, args ...any) (desktop, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logLifecycleLocked("single_instance "+format, append([]any{a.desktop != nil}, args...)...)
	if a.desktop == nil {
		return nil, errors.New("既存ウィンドウはまだ起動準備中です")
	}
	return a.desktop, nil
}

func (a *App) activateFromSingleInstance() error {
	target, err := a.instanceDesktop("activate request: ctx_ready=%t")
	if err != nil {
		return err
	}
	target.Activate()
	return nil
}

func (a *App) openPathsFromSingleInstance(paths []string) error {
	target, err := a.instanceDesktop("open_paths request: ctx_ready=%t count=%d", len(paths))
	if err != nil {
		return err
	}
	target.Activate()
	target.Emit("single-instance:open-paths", paths)
	return nil
}

func (a *App) shutdownFromSingleInstance() error {
	target, err := a.instanceDesktop("shutdown request: ctx_ready=%t")
	if err != nil {
		return err
	}
	go target.Quit()
	return nil
}

// SetMiniWindow は常に手前の小さな窓と通常の窓を切り替える。
func (a *App) SetMiniWindow(enabled bool) error {
	if a.desktop == nil {
		return errDesktopNotReady
	}
	a.desktop.SetMini(enabled)
	return nil
}

func (a *App) QuitAfterSettingsDecision() {
	a.mu.Lock()
	a.allowClose = true
	desktop := a.desktop
	a.logLifecycleLocked("quit after settings decision: ctx_ready=%t", desktop != nil)
	a.mu.Unlock()
	if desktop != nil {
		go desktop.Quit()
	}
}

func (a *App) OpenURL(rawURL string) error {
	trustedURL, err := trustedExternalURL(rawURL)
	if err != nil {
		return err
	}
	if a.desktop == nil {
		return errDesktopNotReady
	}
	a.desktop.OpenURL(trustedURL)
	return nil
}

func trustedExternalURL(rawURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme != "https" {
		return "", fmt.Errorf("開けないURLです")
	}
	switch strings.ToLower(parsed.Hostname()) {
	case "github.com", "hatolife.booth.pm", "support.discord.com", "x.com", "gnupg.org", "keys.openpgp.org", "feedback.vrchat.com":
	default:
		return "", fmt.Errorf("許可されていないURLです")
	}
	return parsed.String(), nil
}

func (a *App) CopyText(text string) error {
	return appcore.WriteClipboardText(text)
}

func (a *App) SelectOutputDirectory(current string) (string, error) {
	return a.selectDirectory("出力先フォルダを選択", current)
}

func (a *App) SelectPhotoDirectory(current string) (string, error) {
	return a.selectDirectory("VRChat写真フォルダを選択", current)
}

func (a *App) SelectScreenshotDirectory(current string) (string, error) {
	return a.selectDirectory("スクリーンショットフォルダを選択", current)
}

func (a *App) selectDirectory(title string, current string) (string, error) {
	dir := pickerDefaultDirectory(current)
	if dir != "" && !filepath.IsAbs(dir) {
		exe, err := os.Executable()
		if err == nil {
			dir = filepath.Join(filepath.Dir(exe), dir)
		}
	}
	if dir == "" || isUnsafePickerDefaultDirectory(dir) {
		dir = ""
	} else if stat, err := os.Stat(dir); err != nil || !stat.IsDir() {
		dir = ""
	}
	if a.desktop == nil {
		return "", errDesktopNotReady
	}
	return a.desktop.ChooseDirectory(title, dir)
}

func pickerDefaultDirectory(current string) string {
	dir := strings.Trim(strings.TrimSpace(current), `"`)
	if dir == "" {
		return ""
	}
	if isUnsafePickerDefaultDirectory(dir) {
		return ""
	}
	return dir
}

func isUnsafePickerDefaultDirectory(dir string) bool {
	dir = strings.TrimSpace(strings.Trim(dir, `"`))
	if dir == "" {
		return false
	}
	lower := strings.ToLower(dir)
	switch {
	case strings.HasPrefix(lower, `\\?\`),
		strings.HasPrefix(lower, `\\.\`),
		strings.HasPrefix(lower, `\\`),
		strings.HasPrefix(lower, `//`):
		return true
	default:
		return false
	}
}
