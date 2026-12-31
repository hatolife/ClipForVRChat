package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

func TestCaptureHistoryReportsScheduledFilesWithoutGrantingLocalDeletion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	cfg := appcore.DefaultConfig()
	cfg.Image.OutputDirectory = filepath.Join(dir, "manual")
	cfg.AutoCapture.Output.Directory = filepath.Join(dir, "scheduled")
	for _, folder := range []string{cfg.Image.OutputDirectory, cfg.AutoCapture.Output.Directory} {
		if err := os.Mkdir(folder, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := appcore.SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	photo := filepath.Join(cfg.AutoCapture.Output.Directory, "front.png")
	composite := filepath.Join(cfg.AutoCapture.Output.Directory, "collage.png")
	manual := filepath.Join(cfg.Image.OutputDirectory, "collage.png")
	outside := filepath.Join(dir, "outside.png")
	for _, file := range []string{photo, photo + ".json", composite, manual, outside} {
		if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries := []appcore.HistoryEntry{
		{ID: "front", Kind: appcore.SourceAutoCapture, OutputPath: photo, SourcePath: photo},
		{ID: "collage", Kind: appcore.SourceAutoCapture, OutputPath: "scheduled/collage.png"},
		{ID: "manual", Kind: appcore.SourceManual, OutputPath: manual},
		{ID: "other", Kind: appcore.SourceManual, OutputPath: photo},
		{ID: "escape", Kind: appcore.SourceAutoCapture, OutputPath: "scheduled/../outside.png"},
		{ID: "deleted", Kind: appcore.SourceAutoCapture, OutputPath: photo, LocalDeleted: true},
		{ID: "missing", Kind: appcore.SourceAutoCapture, OutputPath: "scheduled/missing.png", SourcePath: photo},
	}
	if err := appcore.SaveHistory(appcore.HistoryPath(path), entries); err != nil {
		t.Fatal(err)
	}
	check := func(history []appcore.HistoryEntry, err error) {
		t.Helper()
		if err != nil || len(history) != len(entries) {
			t.Fatalf("history len=%d err=%v", len(history), err)
		}
		for _, item := range history {
			isCapture := item.ID == "front" || item.ID == "collage"
			if item.LocalExists != (isCapture || item.ID == "manual") || item.LocalReadOnly != (isCapture || item.ID == "missing") {
				t.Errorf("entry %q: exists=%t readOnly=%t", item.ID, item.LocalExists, item.LocalReadOnly)
			}
		}
	}
	state, _ := initialUIState(path, nil)
	check(state.History, nil)
	app := NewApp(path, state)
	check(app.GetHistory())
	check(app.SetHistoryPinned("front", true))
	check(app.SetHistoryPinned("front", false))
	check(app.MarkHistoryCleared([]string{"manual"}))
	check(app.DeleteHistoryEntries([]string{"unknown"}))
	check(app.DeleteLocalHistoryFiles([]string{"front", "collage"}))
	for _, file := range []string{photo, photo + ".json", composite, outside} {
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(photo); err != nil {
		t.Fatal(err)
	}
	h, err := app.GetHistory()
	if err != nil || len(h) == 0 || h[0].LocalExists {
		t.Fatalf("missing capture still available: %v", err)
	}
}
