package appcore

import (
	"path/filepath"
	"strings"
	"sync"
)

// PhotoSuppression は自動撮影で撮った写真を、写真フォルダの監視が二重に処理しないようにする。
type PhotoSuppression struct {
	LogPath string

	mu     sync.Mutex
	active int
	paths  map[string]struct{}
}

// Begin は抑止が必要な設定なら抑止を始め、始めたかを返す。
func (s *PhotoSuppression) Begin(cfg Config) bool {
	if !cfg.AutoPhoto.Enabled || !strings.EqualFold(strings.TrimSpace(cfg.AutoCapture.Capture.Mode), "photo") || strings.TrimSpace(cfg.AutoPhoto.PhotoDirectory) == "" {
		return false
	}
	s.mu.Lock()
	s.active++
	s.mu.Unlock()
	AppendDiagnosticLog(s.LogPath, "auto-photo suppression begin: reason=%q photo_dir=%q", "auto_capture_photo", cfg.AutoPhoto.PhotoDirectory)
	return true
}

// End は抑止を終える。
func (s *PhotoSuppression) End() {
	s.mu.Lock()
	if s.active > 0 {
		s.active--
	}
	last := s.active == 0
	s.mu.Unlock()
	if last {
		AppendDiagnosticLog(s.LogPath, "auto-photo suppression end: reason=%q", "auto_capture_photo")
	}
}

// Reserve は指定した写真を、抑止が終わった後でも1回だけ監視の対象から外す。
func (s *PhotoSuppression) Reserve(path string) {
	key := photoSuppressionKey(path)
	if key == "" {
		return
	}
	s.mu.Lock()
	if s.paths == nil {
		s.paths = map[string]struct{}{}
	}
	s.paths[key] = struct{}{}
	s.mu.Unlock()
	AppendDiagnosticLog(s.LogPath, "auto-photo suppression reserve: path=%q", path)
}

// ShouldSkip は監視で見つけた写真を処理しないべきかを返す。
func (s *PhotoSuppression) ShouldSkip(path string) bool {
	key := photoSuppressionKey(path)
	if key == "" {
		return false
	}
	s.mu.Lock()
	active := s.active > 0
	_, reserved := s.paths[key]
	delete(s.paths, key)
	s.mu.Unlock()
	if !active && !reserved {
		return false
	}
	AppendDiagnosticLog(s.LogPath, "auto-photo suppression skip: path=%q active=%t reserved=%t", path, active, reserved)
	return true
}

func photoSuppressionKey(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	cleaned := filepath.Clean(path)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	return strings.ToLower(filepath.Clean(cleaned))
}
