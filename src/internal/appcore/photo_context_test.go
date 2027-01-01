package appcore

import (
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const visitLog = `2026.07.10 21:00:00 Debug      -  User Authenticated: Me (usr_00000000-0000-0000-0000-000000000000)
2026.07.10 21:10:00 Debug      -  [Behaviour] Entering Room: 夜明け前の屋上
2026.07.10 21:10:01 Debug      -  [Behaviour] Joining wrld_aaaa-1111:12345~region(jp)
2026.07.10 21:10:02 Debug      -  [Behaviour] Joining or Creating Room: 夜明け前の屋上
2026.07.10 21:10:03 Debug      -  [Behaviour] OnPlayerJoined Me (usr_00000000-0000-0000-0000-000000000000)
2026.07.10 21:10:04 Debug      -  [Behaviour] OnPlayerJoined しらたま (usr_11111111-1111-1111-1111-111111111111)
2026.07.10 21:10:05 Debug      -  [Udon] OnPlayerJoined / player=Me (local)
2026.07.10 21:10:06 Debug      -  [Udon] OnPlayerJoined / player=しらたま
2026.07.10 21:10:07 Debug      -  [Udon] OnPlayerLeft しらたま
2026.07.10 21:20:00 Debug      -  [Behaviour] OnPlayerJoined Kinako
2026.07.10 21:30:00 Debug      -  [Behaviour] OnPlayerLeft しらたま (usr_11111111-1111-1111-1111-111111111111)
2026.07.10 21:40:00 Debug      -  [Behaviour] OnLeftRoom
2026.07.10 21:41:00 Debug      -  [Behaviour] Entering Room: Sea
2026.07.10 21:41:01 Debug      -  [Behaviour] Joining wrld_bbbb-2222:1
`

func testVisits() []vrchatVisit {
	lines := strings.Split(visitLog, "\n")
	return parseVRChatVisits(func() (string, bool) {
		if len(lines) == 0 {
			return "", false
		}
		line := lines[0]
		lines = lines[1:]
		return line, true
	})
}

func TestVRChatVisitsFindWorldAndUsersAtPhotoTime(t *testing.T) {
	visits := testVisits()
	at := func(clock string) time.Time {
		parsed, err := time.ParseInLocation(vrchatLogTimeLayout, "2026.07.10 "+clock, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	cases := []struct {
		clock string
		world string
		users []string
	}{
		{"21:05:00", "", nil},
		{"21:15:00", "夜明け前の屋上", []string{"しらたま"}},
		{"21:25:00", "夜明け前の屋上", []string{"Kinako", "しらたま"}},
		{"21:35:00", "夜明け前の屋上", []string{"Kinako"}},
		{"21:40:30", "", nil},
		{"21:45:00", "Sea", []string{}},
		{"22:30:00", "", nil},
	}
	for _, tc := range cases {
		visit, ok := findVRChatVisit(visits, at(tc.clock))
		if ok != (tc.world != "") {
			t.Fatalf("%s: found = %t", tc.clock, ok)
		}
		if !ok {
			continue
		}
		if visit.worldName != tc.world || !strings.HasPrefix(visit.worldID, "wrld_") {
			t.Fatalf("%s: visit = %+v", tc.clock, visit)
		}
		if users := visit.usersAt(at(tc.clock)); !reflect.DeepEqual(users, tc.users) {
			t.Fatalf("%s: users = %v, want %v", tc.clock, users, tc.users)
		}
	}
}

func TestAnnotateResultsRespectsLogSettingAndSource(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "output_log_2026-07-10_21-00-00.txt"), []byte(visitLog), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.AutoCapture.Presence.OutputLogDirectory = dir
	takenAt, _ := time.ParseInLocation(vrchatLogTimeLayout, "2026.07.10 21:15:00", time.Local)
	stamp := takenAt.Format(time.RFC3339)
	build := func() []Result {
		return []Result{{Kind: SourcePhoto, TakenAt: stamp}, {Kind: SourceManual, SourcePath: "cat.png", TakenAt: stamp}, {Kind: SourceManual, SourcePath: "VRChat_x.png", TakenAt: stamp}}
	}
	results := build()
	AnnotateResultsWithVRChatContext(cfg, results)
	if results[0].WorldName != "夜明け前の屋上" || results[1].WorldName != "" || results[2].WorldName != "夜明け前の屋上" {
		t.Fatalf("results = %+v", results)
	}
	cfg.AutoCapture.Presence.WatchOutputLog = false
	results = build()
	AnnotateResultsWithVRChatContext(cfg, results)
	if results[0].WorldName != "" || results[0].Users != nil {
		t.Fatalf("log reading is off, results = %+v", results)
	}
}

func TestAutomationInheritsLegacyOutputSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"output":{"saveLocal":false,"uploadDiscord":true,"detectQrCodeUrls":true,"copySingleUrlToClipboard":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	want := ImageActionsConfig{Resize: true, UploadDiscord: true, DetectQR: true}
	if *cfg.Automation.Photo != want || *cfg.Automation.Screenshot != want || *cfg.Automation.AutoCapture != (AutoCaptureActionsConfig{}) || !*cfg.Automation.ManualResize {
		t.Fatalf("automation = %+v", cfg.Automation)
	}
	cfg.Automation.Photo.UploadDiscord = false
	if cfg.ForSource(SourcePhoto).Output.UploadDiscord || !cfg.ForSource(SourceScreenshot).Output.UploadDiscord || !cfg.ForSource(SourceManual).Output.UploadDiscord {
		t.Fatal("each source must keep its own actions")
	}
}

func TestResizeAutoCaptureImageKeepsVRChatOriginal(t *testing.T) {
	photos, output := t.TempDir(), t.TempDir()
	cfg := DefaultConfig()
	cfg.Image.MaxWidth, cfg.Image.MaxHeight = 100, 100
	cfg.AutoCapture.Output.Directory = output
	encoded, err := EncodeImage(image.NewRGBA(image.Rect(0, 0, 400, 200)), "png", 90)
	if err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(photos, "VRChat_a.png")
	owned := filepath.Join(output, "shot.png")
	for _, path := range []string{original, owned} {
		if err := os.WriteFile(path, encoded.Data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	reduced, err := resizeAutoCaptureImage(cfg, original)
	if err != nil || filepath.Dir(reduced) != output {
		t.Fatalf("path = %q err = %v", reduced, err)
	}
	replaced, err := resizeAutoCaptureImage(cfg, owned)
	if err != nil || replaced != owned {
		t.Fatalf("path = %q err = %v", replaced, err)
	}
	for path, width := range map[string]int{original: 400, reduced: 100, owned: 100} {
		img, _, err := DecodeImageFile(path)
		if err != nil || img.Bounds().Dx() != width {
			t.Fatalf("%s: err = %v", path, err)
		}
	}
}
