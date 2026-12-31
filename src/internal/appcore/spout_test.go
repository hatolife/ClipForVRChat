package appcore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestValidateCapturedImageRejectsBlankFrames(t *testing.T) {
	tests := []struct {
		name string
		fill color.RGBA
		want string
	}{
		{name: "white", fill: color.RGBA{R: 255, G: 255, B: 255, A: 255}, want: "ほぼ白"},
		{name: "black", fill: color.RGBA{A: 255}, want: "ほぼ黒"},
		{name: "transparent", fill: color.RGBA{}, want: "ほぼ透明"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "capture.png")
			writeSolidPNG(t, path, tt.fill)
			_, err := validateCapturedImage(path, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestValidateCapturedImageAcceptsVariedFrame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "capture.png")
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 8), G: uint8(y * 8), B: 80, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := validateCapturedImage(path, nil); err != nil {
		t.Fatal(err)
	}
}

func TestClassifySpoutCaptureFailure(t *testing.T) {
	tests := []struct {
		name     string
		result   SpoutCaptureResult
		wantKind spoutCaptureFailureKind
		wantText string
	}{
		{
			name:     "sender missing",
			result:   SpoutCaptureResult{Code: "sender_not_found"},
			wantKind: spoutCaptureFailureKindSenderMissing,
			wantText: "Spout senderがありません。",
		},
		{
			name:     "old timeout is no new frame",
			result:   SpoutCaptureResult{Code: "capture_timeout"},
			wantKind: spoutCaptureFailureKindNoNewFrame,
			wantText: "新しいフレームを受信できませんでした",
		},
		{
			name:     "no new frame",
			result:   SpoutCaptureResult{Code: "capture_no_new_frame"},
			wantKind: spoutCaptureFailureKindNoNewFrame,
			wantText: "新しいフレームを受信できませんでした",
		},
		{
			name:     "receive stalled",
			result:   SpoutCaptureResult{Code: "capture_receive_stalled"},
			wantKind: spoutCaptureFailureKindReceiveStalled,
			wantText: "画像を受信できませんでした",
		},
		{
			name:     "transparent frame",
			result:   SpoutCaptureResult{Code: "capture_blank_frame", FrameStats: &SpoutFrameStats{Samples: 1024, TransparentRatio: 1}},
			wantKind: spoutCaptureFailureKindTransparentFrame,
			wantText: "ほぼ透明",
		},
		{
			name: "transparent frame with stuck sender frame",
			result: SpoutCaptureResult{
				Code:              "capture_blank_frame",
				Frame:             0,
				FirstFrame:        0,
				LastReceivedFrame: 0,
				ReceiveSuccesses:  264,
				FrameStats:        &SpoutFrameStats{Samples: 1024, TransparentRatio: 1},
			},
			wantKind: spoutCaptureFailureKindTransparentFrame,
			wantText: "frame番号が進まず",
		},
		{
			name:     "black frame",
			result:   SpoutCaptureResult{Code: "capture_blank_frame", FrameStats: &SpoutFrameStats{Samples: 1024, Mean: 0, Stddev: 0, NearBlackRatio: 1}},
			wantKind: spoutCaptureFailureKindBlackFrame,
			wantText: "ほぼ黒一色",
		},
		{
			name:     "white frame",
			result:   SpoutCaptureResult{Code: "capture_blank_frame", FrameStats: &SpoutFrameStats{Samples: 1024, Mean: 255, Stddev: 0, NearWhiteRatio: 1}},
			wantKind: spoutCaptureFailureKindWhiteFrame,
			wantText: "ほぼ白一色",
		},
		{
			name:     "fallback message",
			result:   SpoutCaptureResult{Code: "custom_error", Message: "custom detail"},
			wantKind: spoutCaptureFailureKindUnknown,
			wantText: "custom detail",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind, message := classifySpoutCaptureFailure(tt.result)
			if kind != tt.wantKind {
				t.Fatalf("kind = %q, want %q", kind, tt.wantKind)
			}
			if !strings.Contains(message, tt.wantText) {
				t.Fatalf("message = %q, want substring %q", message, tt.wantText)
			}
		})
	}
}

func TestClassifyCapturedImageValidationFailure(t *testing.T) {
	tests := []struct {
		name     string
		stats    capturedImageStats
		wantKind spoutCaptureFailureKind
		wantText string
	}{
		{
			name:     "transparent",
			stats:    capturedImageStats{TransparentRatio: 1},
			wantKind: spoutCaptureFailureKindTransparentFrame,
			wantText: "ほぼ透明",
		},
		{
			name:     "black",
			stats:    capturedImageStats{NearBlackRatio: 1, Stddev: 0},
			wantKind: spoutCaptureFailureKindBlackFrame,
			wantText: "ほぼ黒一色",
		},
		{
			name:     "white",
			stats:    capturedImageStats{NearWhiteRatio: 1, Stddev: 0},
			wantKind: spoutCaptureFailureKindWhiteFrame,
			wantText: "ほぼ白一色",
		},
		{
			name:     "decode fallback",
			stats:    capturedImageStats{},
			wantKind: spoutCaptureFailureKindInvalidImage,
			wantText: "decode failed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind, message := classifyCapturedImageValidationFailure(tt.stats, fmt.Errorf("decode failed"))
			if kind != tt.wantKind {
				t.Fatalf("kind = %q, want %q", kind, tt.wantKind)
			}
			if !strings.Contains(message, tt.wantText) {
				t.Fatalf("message = %q, want substring %q", message, tt.wantText)
			}
		})
	}
}

func TestSpoutListSenderSelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		auto bool
		want []string
	}{
		{"Named Camera", false, []string{"--list-senders", "--sender", "Named Camera"}},
		{"Named Camera", true, []string{"--list-senders"}},
		{"  ", false, []string{"--list-senders"}},
	} {
		cfg := AutoCaptureStreamConfig{SpoutSenderName: tc.name, SpoutAutoSelect: tc.auto}
		if got := withSpoutSender([]string{"--list-senders"}, cfg); !slices.Equal(got, tc.want) {
			t.Errorf("name=%q auto=%t: args=%q, want %q", tc.name, tc.auto, got, tc.want)
		}
	}
}

func TestSpoutCaptureArgsDebugRecording(t *testing.T) {
	args := spoutCaptureArgs(AutoCaptureStreamConfig{
		SpoutAutoSelect:         true,
		DebugRecordingEnabled:   true,
		DebugFrameCount:         12,
		DebugRecordingDirectory: "",
	}, "capture.png", 1500*time.Millisecond)
	if strings.Contains(strings.Join(args, " "), "--debug-dir") {
		t.Fatalf("args = %v, debug args should require runtime debug directory", args)
	}

	args = spoutCaptureArgs(AutoCaptureStreamConfig{
		SpoutAutoSelect:         false,
		SpoutSenderName:         "VRChat Stream Camera",
		DebugRecordingEnabled:   true,
		DebugFrameCount:         12,
		DebugRecordingDirectory: filepath.Join("out", "spout-debug", "session"),
	}, "capture.png", 1500*time.Millisecond)
	joined := strings.Join(args, "\n")
	for _, want := range []string{"--sender", "VRChat Stream Camera", "--debug-dir", filepath.Join("out", "spout-debug", "session"), "--debug-frames", "12"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args = %v, want %q", args, want)
		}
	}
}

func TestSpoutCaptureSessionArgs(t *testing.T) {
	args := spoutCaptureSessionArgs(AutoCaptureStreamConfig{
		SpoutAutoSelect:         false,
		SpoutSenderName:         "VRChat Stream Camera",
		DebugFrameCount:         999,
		DebugRecordingDirectory: filepath.Join("out", "debug"),
	}, filepath.Join("out", "session"), 100*time.Millisecond)
	joined := strings.Join(args, "\n")
	for _, want := range []string{
		"--capture-session",
		"--output-dir",
		filepath.Join("out", "session"),
		"--timeout-ms",
		"100",
		"--sender",
		"VRChat Stream Camera",
		"--debug-dir",
		filepath.Join("out", "debug"),
		"--debug-frames",
		"120",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args = %v, want %q", args, want)
		}
	}
}

func TestScanSpoutCaptureSessionResponses(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	responses := scanSpoutCaptureSessionResponses(ctx, strings.NewReader("{\"ok\":true,\"event\":\"captured\",\"index\":2,\"frame\":42}\n"))
	read := <-responses
	if read.err != nil {
		t.Fatal(read.err)
	}
	if read.response.Event != "captured" || read.response.Index != 2 || read.response.Frame != 42 {
		t.Fatalf("response = %+v", read.response)
	}
}

func TestSpoutCaptureSessionCaptureAndFinishProtocol(t *testing.T) {
	responses := make(chan spoutCaptureSessionRead, 3)
	responses <- spoutCaptureSessionRead{response: spoutCaptureSessionResponse{
		SpoutCaptureResult: SpoutCaptureResult{OK: true, SenderName: "VRChat Stream Camera", Frame: 41},
		Event:              "captured",
		Index:              1,
	}}
	responses <- spoutCaptureSessionRead{response: spoutCaptureSessionResponse{
		SpoutCaptureResult: SpoutCaptureResult{OK: true, OutputPath: "frame-0001.png"},
		Event:              "written",
		Index:              1,
	}}
	responses <- spoutCaptureSessionRead{response: spoutCaptureSessionResponse{
		SpoutCaptureResult: SpoutCaptureResult{OK: true},
		Event:              "complete",
		Count:              1,
		Requested:          1,
	}}
	close(responses)

	var commands bytes.Buffer
	session := &spoutCaptureSession{
		ctx:       context.Background(),
		stdin:     nopWriteCloser{Writer: &commands},
		responses: responses,
		outputDir: t.TempDir(),
	}
	captured, err := session.Capture()
	if err != nil {
		t.Fatal(err)
	}
	if captured.Index != 1 || captured.Frame != 41 {
		t.Fatalf("captured = %+v", captured)
	}
	written, err := session.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if got := written[1].OutputPath; got != "frame-0001.png" {
		t.Fatalf("written[1].OutputPath = %q", got)
	}
	if got := commands.String(); got != "capture\nfinish\n" {
		t.Fatalf("commands = %q", got)
	}
}

func TestSpoutCaptureSessionRejectedCaptureCanContinue(t *testing.T) {
	responses := make(chan spoutCaptureSessionRead, 2)
	responses <- spoutCaptureSessionRead{response: spoutCaptureSessionResponse{
		SpoutCaptureResult: SpoutCaptureResult{OK: false, Code: "capture_no_new_frame", Message: "no frame"},
		Event:              "captured",
		Index:              1,
	}}
	responses <- spoutCaptureSessionRead{response: spoutCaptureSessionResponse{
		SpoutCaptureResult: SpoutCaptureResult{OK: true, Frame: 42},
		Event:              "captured",
		Index:              2,
	}}
	close(responses)

	var commands bytes.Buffer
	session := &spoutCaptureSession{
		ctx:       context.Background(),
		stdin:     nopWriteCloser{Writer: &commands},
		responses: responses,
	}
	first, err := session.Capture()
	if err == nil || first.Index != 1 {
		t.Fatalf("first = %+v, err = %v", first, err)
	}
	second, err := session.Capture()
	if err != nil {
		t.Fatal(err)
	}
	if second.Index != 2 || second.Frame != 42 {
		t.Fatalf("second = %+v", second)
	}
	if session.finished {
		t.Fatal("helper-level capture rejection must not finish the session")
	}
}

func TestInstallSpoutSessionFrame(t *testing.T) {
	sessionDir := t.TempDir()
	source := filepath.Join(sessionDir, "frame-0001.png")
	writeVariedPNG(t, source)
	destination := filepath.Join(t.TempDir(), "capture.png")

	result, err := installSpoutSessionFrame(sessionDir, 1, SpoutCaptureResult{
		OK:         true,
		OutputPath: source,
	}, destination, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.OutputPath != destination {
		t.Fatalf("OutputPath = %q, want %q", result.OutputPath, destination)
	}
	if _, err := os.Stat(destination); err != nil {
		t.Fatalf("destination: %v", err)
	}
	if _, err := os.Stat(source); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source should be moved, err = %v", err)
	}
}

func TestInstallSpoutSessionFrameRejectsUnexpectedReportedPath(t *testing.T) {
	sessionDir := t.TempDir()
	source := filepath.Join(sessionDir, "frame-0001.png")
	writeVariedPNG(t, source)
	destination := filepath.Join(t.TempDir(), "capture.png")

	_, err := installSpoutSessionFrame(sessionDir, 1, SpoutCaptureResult{
		OK:         true,
		OutputPath: filepath.Join(t.TempDir(), "frame-0001.png"),
	}, destination, nil)
	if err == nil || !strings.Contains(err.Error(), "予期しない出力パス") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("source must remain after rejection: %v", err)
	}
}

type nopWriteCloser struct {
	io.Writer
}

func (nopWriteCloser) Close() error {
	return nil
}

func writeVariedPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 8), G: uint8(y * 8), B: uint8((x + y) * 4), A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeSolidPNG(t *testing.T, path string, fill color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
