package main

import (
	"embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	arg "github.com/alexflint/go-arg"
	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

type cliArgs struct {
	Version bool `arg:"--version" help:"バージョンを表示して終了します"`
}

func (cliArgs) Description() string {
	return "ClipForVRChat"
}

func main() {
	stdout, stderr, cleanup := cliOutputWriters(os.Args[1:], os.Stdout, os.Stderr)
	defer cleanup()
	if handled, exitCode := handleCLIArgs(os.Args[1:], stdout, stderr); handled {
		os.Exit(exitCode)
	}
	appcore.SetOSCVersionNotice(appVersion())

	args := os.Args[1:]
	imageArgs, encryptionArgs := splitStartupPaths(args)
	for _, path := range encryptionArgs {
		outputPath, err := encryptPathWithPublicKey(path)
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", path, err)
			os.Exit(1)
		}
		fmt.Fprintf(stdout, "Encrypted: %s\n", outputPath)
	}
	if len(args) > 0 && len(imageArgs) == 0 {
		return
	}
	args = imageArgs

	instance, err := initializeSingleInstance(stderr, args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		os.Exit(1)
	}
	if instance == nil {
		return
	}
	defer instance.Close()

	configPath := defaultConfigPath()
	if state, showUI := initialUIState(configPath, args); showUI {
		runUI(configPath, state, instance)
	}
}

func splitStartupPaths(paths []string) (imagePaths []string, encryptionPaths []string) {
	for _, path := range paths {
		if isStartupImagePath(path) {
			imagePaths = append(imagePaths, path)
		} else {
			encryptionPaths = append(encryptionPaths, path)
		}
	}
	return imagePaths, encryptionPaths
}

func isStartupImagePath(path string) bool {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".webp":
		return true
	default:
		return false
	}
}

func handleCLIArgs(args []string, stdout io.Writer, stderr io.Writer) (bool, int) {
	var parsed cliArgs
	parser, err := arg.NewParser(arg.Config{Program: "ClipForVRChat"}, &parsed)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return true, 2
	}
	if err := parser.Parse(args); err != nil {
		if err == arg.ErrHelp {
			parser.WriteHelp(stdout)
			return true, 0
		}
		return false, 0
	}
	if parsed.Version {
		fmt.Fprintf(stdout, "ClipForVRChat %s\n", appVersion())
		return true, 0
	}
	return false, 0
}

func shouldExitWithoutUI(cfg appcore.Config, results []appcore.Result, copyErr error) bool {
	if cfg.Output.ShowUI == "always" {
		return false
	}
	if copyErr != nil {
		return false
	}
	if len(results) != 1 || hasErrors(results) {
		return false
	}
	if cfg.Output.ShowUI == "never" {
		return true
	}
	return results[0].URL != "" && cfg.Output.CopySingleURLToClipboard
}

func hasErrors(results []appcore.Result) bool {
	for _, result := range results {
		if result.Error != "" {
			return true
		}
	}
	return false
}

func mustGetwd() string {
	wd, err := os.Getwd()
	if err != nil {
		return "error:" + err.Error()
	}
	return wd
}

func defaultConfigPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "config.json"
	}
	return appcore.ConfigPath(exe)
}
