package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDesktop はウィンドウを開かずに、画面への依頼を記録する。
type fakeDesktop struct {
	events    []string
	activated int
	mini      bool
}

func (d *fakeDesktop) Emit(name string, _ any)                        { d.events = append(d.events, name) }
func (d *fakeDesktop) Activate()                                      { d.activated++ }
func (d *fakeDesktop) Quit()                                          {}
func (d *fakeDesktop) OpenURL(string)                                 {}
func (d *fakeDesktop) ChooseImage() (string, error)                   { return "collage.png", nil }
func (d *fakeDesktop) ChooseDirectory(string, string) (string, error) { return "", nil }
func (d *fakeDesktop) FitInitialSize()                                {}
func (d *fakeDesktop) SetMini(enabled bool)                           { d.mini = enabled }

func TestAppUsesAttachedDesktop(t *testing.T) {
	app := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{})
	if err := app.openPathsFromSingleInstance([]string{"a.png"}); err == nil {
		t.Fatal("画面の準備前に依頼を受け付けた。")
	}
	if err := app.SetMiniWindow(true); err == nil {
		t.Fatal("画面の準備前に小さな窓へ切り替えた。")
	}
	target := &fakeDesktop{}
	app.attachDesktop(target)
	if err := app.openPathsFromSingleInstance([]string{"a.png"}); err != nil {
		t.Fatal(err)
	}
	if err := app.SetMiniWindow(true); err != nil {
		t.Fatal(err)
	}
	if target.activated != 1 || !target.mini || len(target.events) != 1 || target.events[0] != "single-instance:open-paths" {
		t.Fatalf("desktop = %+v", target)
	}
}

func TestWailsIsUsedOnlyByDesktopImplementation(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == "node_modules" || entry.Name() == "dist") {
			return filepath.SkipDir
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") || path == "desktop_wails.go" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), "\t\"github.com/wailsapp/wails/v2") {
			t.Errorf("%s がWailsを直接使っている。desktop_wails.goへ置くこと。", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
