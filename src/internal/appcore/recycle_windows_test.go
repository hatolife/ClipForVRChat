//go:build windows

package appcore

import (
	"os"
	"path/filepath"
	"testing"
)

// Run by explicit opt-in only. This creates a new throwaway image and leaves
// that single file in the Windows Recycle Bin. Never operate on existing files.
func TestRecycleSyntheticPhotoWindows(t *testing.T) {
	if os.Getenv("CLIP_TEST_RECYCLE_SYNTHETIC_PHOTO") != "1" {
		t.Skip("Windowsごみ箱の実機テスト")
	}
	dir := t.TempDir()
	file, err := os.CreateTemp(dir, "ClipForVRChat_ごみ箱テスト_*.png")
	if err != nil {
		t.Fatal(err)
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	writeTestPNG(t, name, 16, 16)
	if err := moveToRecycleBin(name, func() bool { return false }); err == nil {
		t.Fatal("failed verification should block recycling")
	}
	fi, err := os.Lstat(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := moveToRecycleBin(name, func() bool {
		now, err := os.Lstat(name)
		return err == nil && os.SameFile(fi, now) && filepath.Dir(name) == dir
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatal("test image still present")
	}
	t.Log("recycled", filepath.Base(name))
}
