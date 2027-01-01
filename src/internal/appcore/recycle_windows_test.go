//go:build windows

package appcore

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPhotoRecycleShortDirectoryName(t *testing.T) {
	root := filepath.Join(t.TempDir(), "photos with long names")
	output := filepath.Join(root, "output")
	if err := os.MkdirAll(output, 0700); err != nil {
		t.Fatal(err)
	}
	full, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(full)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, windows.MAX_PATH)
	n, err := windows.GetShortPathName(name, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || n >= uint32(len(buf)) {
		t.Fatalf("GetShortPathName: %v, length %d", err, n)
	}
	short := windows.UTF16ToString(buf[:n])
	if samePath(full, short) {
		t.Skip("8.3 names are disabled on this volume")
	}
	b := photoRecycleBatch{root: short, output: filepath.Join(full, "output")}
	photo := filepath.Join(short, "original.png")
	writeTestPNG(t, photo, 128, 64)
	if !b.contains(photo) {
		t.Fatal("short directory name incorrectly treated as a link")
	}
	saved := filepath.Join(short, "output", "copy.png")
	writeTestPNG(t, saved, 128, 64)
	if b.contains(saved) {
		t.Fatal("short directory name bypassed output exclusion")
	}
}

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
