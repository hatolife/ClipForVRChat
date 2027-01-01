package appcore

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	spoutHelperFileName = "spout-capture.exe"
	spoutLibraryDLLName = "SpoutLibrary.dll"
)

var (
	spoutHelperCacheDirForTest       string
	embeddedSpoutHelperAvailableFunc = embeddedSpoutHelperAvailable
	resolveEmbeddedSpoutHelperFunc   = resolveEmbeddedSpoutHelper
	spoutHelperNextToExecutableFunc  = spoutHelperNextToExecutable
)

type SpoutSenderInfo struct {
	Name     string `json:"name"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	HostPath string `json:"hostPath,omitempty"`
}

type SpoutListResult struct {
	OK      bool              `json:"ok"`
	Code    string            `json:"code,omitempty"`
	Message string            `json:"message,omitempty"`
	Senders []SpoutSenderInfo `json:"senders,omitempty"`
}

type SpoutCaptureResult struct {
	OK                bool              `json:"ok"`
	Code              string            `json:"code,omitempty"`
	Message           string            `json:"message,omitempty"`
	SenderName        string            `json:"senderName,omitempty"`
	Width             int               `json:"width,omitempty"`
	Height            int               `json:"height,omitempty"`
	Frame             int64             `json:"frame,omitempty"`
	FrameState        string            `json:"frameState,omitempty"`
	ReceiveAttempts   int               `json:"receiveAttempts,omitempty"`
	ReceiveSuccesses  int               `json:"receiveSuccesses,omitempty"`
	FirstFrame        int64             `json:"firstFrame,omitempty"`
	LastReceivedFrame int64             `json:"lastReceivedFrame,omitempty"`
	FrameStats        *SpoutFrameStats  `json:"frameStats,omitempty"`
	FrameStatsText    string            `json:"frameStatsText,omitempty"`
	CapturedAt        string            `json:"capturedAt,omitempty"`
	OutputPath        string            `json:"outputPath,omitempty"`
	DebugDir          string            `json:"debugDir,omitempty"`
	DebugFrames       int               `json:"debugFrames,omitempty"`
	Senders           []SpoutSenderInfo `json:"senders,omitempty"`
}

type spoutCaptureSessionResponse struct {
	SpoutCaptureResult
	SameAsFirst  bool   `json:"sameAsFirst,omitempty"`
	StableLayout bool   `json:"stableLayout,omitempty"`
	Event        string `json:"event"`
	Index        int    `json:"index,omitempty"`
	Count        int    `json:"count,omitempty"`
	Requested    int    `json:"requested,omitempty"`
}

type spoutCaptureSessionRead struct {
	response spoutCaptureSessionResponse
	err      error
}

type synchronizedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (buffer *synchronizedBuffer) Write(data []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.buffer.Write(data)
}

func (buffer *synchronizedBuffer) Bytes() []byte {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return append([]byte(nil), buffer.buffer.Bytes()...)
}

type spoutCaptureSession struct {
	ctx       context.Context
	cancel    context.CancelFunc
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	responses <-chan spoutCaptureSessionRead
	stderr    *synchronizedBuffer
	outputDir string
	logPath   string

	waitOnce sync.Once
	waitErr  error
	finished bool
}

type SpoutFrameStats struct {
	Samples          int     `json:"samples,omitempty"`
	Mean             float64 `json:"mean,omitempty"`
	Stddev           float64 `json:"stddev,omitempty"`
	NearWhiteRatio   float64 `json:"nearWhiteRatio,omitempty"`
	NearBlackRatio   float64 `json:"nearBlackRatio,omitempty"`
	TransparentRatio float64 `json:"transparentRatio,omitempty"`
}

type SpoutHelperStatus struct {
	SendersChecked bool              `json:"sendersChecked"`
	Available      bool              `json:"available"`
	Path           string            `json:"path,omitempty"`
	Version        string            `json:"version,omitempty"`
	Message        string            `json:"message"`
	Senders        []SpoutSenderInfo `json:"senders,omitempty"`
}

type SpoutHelperVersionResult struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

type capturedImageStats struct {
	Format           string
	Width            int
	Height           int
	Samples          int
	Mean             float64
	Stddev           float64
	NearWhiteRatio   float64
	NearBlackRatio   float64
	TransparentRatio float64
}

func ResolveSpoutHelperPath(helperPath string) (string, error) {
	helperPath = strings.Trim(strings.TrimSpace(helperPath), `"`)
	useEmbeddedFallback := helperPath == "" || helperPath == spoutHelperFileName
	if helperPath == "" {
		helperPath = spoutHelperFileName
	}
	if strings.ContainsAny(helperPath, `\/`) || filepath.IsAbs(helperPath) {
		info, err := os.Stat(helperPath)
		if err != nil {
			return "", fmt.Errorf("Spout helperが見つかりません: %w", err)
		}
		if info.IsDir() {
			return "", fmt.Errorf("Spout helperパスがフォルダを指しています。spout-capture.exeを指定してください")
		}
		return helperPath, nil
	}
	if useEmbeddedFallback && embeddedSpoutHelperAvailableFunc() {
		embedded, err := resolveEmbeddedSpoutHelperFunc()
		if err != nil {
			return "", err
		}
		return embedded, nil
	}
	if candidate, ok := spoutHelperNextToExecutableFunc(helperPath); ok {
		return candidate, nil
	}
	resolved, err := exec.LookPath(helperPath)
	if err != nil {
		return "", fmt.Errorf("Spout helperが見つかりません。単一exe版では埋め込みhelperを利用します。分離版zipを使う場合は%sをアプリと同じフォルダに置くか、設定でhelperパスを指定してください", spoutHelperFileName)
	}
	return resolved, nil
}

func spoutHelperNextToExecutable(helperPath string) (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	candidate := filepath.Join(filepath.Dir(exe), helperPath)
	if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
		return candidate, true
	}
	return "", false
}

func embeddedSpoutHelperAvailable() bool {
	return embeddedSpoutAvailable && len(embeddedSpoutHelperEXE) > 0 && len(embeddedSpoutLibraryDLL) > 0
}

func resolveEmbeddedSpoutHelper() (string, error) {
	dir, err := embeddedSpoutHelperDir(embeddedSpoutHelperEXE, embeddedSpoutLibraryDLL)
	if err != nil {
		return "", err
	}
	helperPath := filepath.Join(dir, spoutHelperFileName)
	dllPath := filepath.Join(dir, spoutLibraryDLLName)
	if err := ensureEmbeddedSpoutFile(helperPath, embeddedSpoutHelperEXE, true); err != nil {
		return "", err
	}
	if err := ensureEmbeddedSpoutFile(dllPath, embeddedSpoutLibraryDLL, false); err != nil {
		return "", err
	}
	return helperPath, nil
}

func embeddedSpoutHelperDir(helperData []byte, dllData []byte) (string, error) {
	root := spoutHelperCacheRoot()
	if root == "" {
		return "", fmt.Errorf("埋め込みSpout helperの展開先を決定できません")
	}
	hasher := sha256.New()
	writeEmbeddedSpoutHashPart(hasher, spoutHelperFileName, helperData)
	writeEmbeddedSpoutHashPart(hasher, spoutLibraryDLLName, dllData)
	sum := hasher.Sum(nil)
	return filepath.Join(root, hex.EncodeToString(sum[:])[:16]), nil
}

func writeEmbeddedSpoutHashPart(hasher interface {
	Write([]byte) (int, error)
}, name string, data []byte) {
	var size [8]byte
	binary.LittleEndian.PutUint64(size[:], uint64(len(data)))
	_, _ = hasher.Write([]byte(name))
	_, _ = hasher.Write([]byte{0})
	_, _ = hasher.Write(size[:])
	_, _ = hasher.Write(data)
}

func spoutHelperCacheRoot() string {
	if spoutHelperCacheDirForTest != "" {
		return spoutHelperCacheDirForTest
	}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		return filepath.Join(cacheDir, "ClipForVRChat", "spout-helper")
	}
	return filepath.Join(os.TempDir(), "ClipForVRChat", "spout-helper")
}

func CleanupEmbeddedSpoutHelperCache() error {
	root := spoutHelperCacheRoot()
	cleaned := filepath.Clean(root)
	if cleaned == "" || cleaned == "." || cleaned == string(filepath.Separator) {
		return fmt.Errorf("Spout helper cache cleanup refused unsafe path: %q", root)
	}
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		err = os.RemoveAll(cleaned)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

func ensureEmbeddedSpoutFile(path string, data []byte, executable bool) error {
	if len(data) == 0 {
		return fmt.Errorf("埋め込みSpout helper資産が空です: %s", filepath.Base(path))
	}
	expected := sha256.Sum256(data)
	if existing, err := os.ReadFile(path); err == nil {
		actual := sha256.Sum256(existing)
		if actual == expected {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), privateDirMode); err != nil {
		return fmt.Errorf("埋め込みSpout helperの展開フォルダを作成できません: %w", err)
	}
	mode := privateFileMode
	if executable {
		mode = 0700
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		return fmt.Errorf("埋め込みSpout helperを展開できません: %w", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("埋め込みSpout helperの権限を設定できません: %w", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("展開したSpout helperを検証できません: %w", err)
	}
	actual := sha256.Sum256(written)
	if actual != expected {
		return fmt.Errorf("展開したSpout helperのSHA-256が一致しません: %s", filepath.Base(path))
	}
	return nil
}

func CheckSpoutHelper(ctx context.Context, cfg AutoCaptureStreamConfig, logPath string) SpoutHelperStatus {
	helper, err := ResolveSpoutHelperPath(cfg.SpoutHelperPath)
	if err != nil {
		diagAutoCapture(logPath, "spout helper check missing: path=%q err=%v", cfg.SpoutHelperPath, err)
		return SpoutHelperStatus{Available: false, Message: err.Error()}
	}
	version, versionErr := checkSpoutHelperVersion(ctx, helper, logPath)
	if versionErr != nil {
		diagAutoCapture(logPath, "spout helper version error: helper=%q err=%v", helper, versionErr)
		return SpoutHelperStatus{Available: false, Path: helper, Message: "Spout helperは見つかりましたが実行確認に失敗しました: " + versionErr.Error()}
	}
	list, err := ListSpoutSenders(ctx, cfg, logPath)
	if err != nil {
		diagAutoCapture(logPath, "spout helper check list error: helper=%q err=%v", helper, err)
		return SpoutHelperStatus{Available: true, Path: helper, Version: version, Message: "Spout helperは実行できますが、sender一覧取得に失敗しました: " + err.Error(), Senders: list.Senders}
	}
	msg := "Spout helperを利用できます。"
	if len(list.Senders) == 0 {
		msg = "Spoutの送信元がありません。VRChatのストリームカメラで「Spoutストリーム」をオンにしてください。"
	}
	return SpoutHelperStatus{Available: true, Path: helper, Version: version, Message: msg, Senders: list.Senders, SendersChecked: true}
}

func checkSpoutHelperVersion(ctx context.Context, helper string, logPath string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	commandCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(commandCtx, helper, "--version") // #nosec G204 -- local helper path from config or release folder.
	hideSpoutHelperWindow(cmd)
	output, err := cmd.CombinedOutput()
	trimmed := trimCommandOutput(output)
	if commandCtx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("Spout helper --versionがタイムアウトしました")
	}
	if err != nil {
		return "", fmt.Errorf("Spout helper --versionに失敗しました: %v %s", err, trimmed)
	}
	var result SpoutHelperVersionResult
	if err := json.Unmarshal(output, &result); err != nil {
		return "", fmt.Errorf("Spout helper version JSONを解析できません: %w %s", err, trimmed)
	}
	if !result.OK {
		if result.Message == "" {
			result.Message = result.Code
		}
		return "", errors.New(result.Message)
	}
	diagAutoCapture(logPath, "spout helper version success: helper=%q version=%q", helper, result.Version)
	return result.Version, nil
}

// 一覧、単発、セッションで明示した名前を同じ条件で渡す。
// 一覧から消えた送信元も、共有テクスチャが有効なら直接受信できる。
func withSpoutSender(args []string, cfg AutoCaptureStreamConfig) []string {
	if cfg.SpoutAutoSelect || strings.TrimSpace(cfg.SpoutSenderName) == "" {
		return args
	}
	return append(args, "--sender", cfg.SpoutSenderName)
}

func ListSpoutSenders(ctx context.Context, cfg AutoCaptureStreamConfig, logPath string) (SpoutListResult, error) {
	helper, err := ResolveSpoutHelperPath(cfg.SpoutHelperPath)
	if err != nil {
		return SpoutListResult{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timeout := time.Duration(cfg.CaptureTimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	diagAutoCapture(logPath, "spout list begin: helper=%q timeout_ms=%d", helper, timeout.Milliseconds())
	args := withSpoutSender([]string{"--list-senders"}, cfg)
	cmd := exec.CommandContext(commandCtx, helper, args...) // #nosec G204 -- local helper path from config or release folder.
	hideSpoutHelperWindow(cmd)
	output, err := cmd.CombinedOutput()
	trimmed := trimCommandOutput(output)
	if commandCtx.Err() == context.DeadlineExceeded {
		return SpoutListResult{}, fmt.Errorf("Spout sender一覧取得がタイムアウトしました")
	}
	var result SpoutListResult
	parseErr := json.Unmarshal(output, &result)
	if parseErr != nil {
		if err != nil {
			return SpoutListResult{}, fmt.Errorf("Spout sender一覧取得に失敗しました: %v %s", err, trimmed)
		}
		return SpoutListResult{}, fmt.Errorf("Spout helperのsender一覧JSONを解析できません: %w %s", parseErr, trimmed)
	}
	if err != nil {
		if result.Message == "" {
			result.Message = result.Code
		}
		return result, fmt.Errorf("Spout sender一覧取得に失敗しました: %v %s", err, result.Message)
	}
	if !result.OK {
		if result.Message == "" {
			result.Message = result.Code
		}
		return result, errors.New(result.Message)
	}
	diagAutoCapture(logPath, "spout list success: helper=%q senders=%d", helper, len(result.Senders))
	return result, nil
}

func captureStreamFrameWithSpout(ctx context.Context, cfg AutoCaptureStreamConfig, outputPath string, logPath string) (SpoutCaptureResult, error) {
	helper, err := ResolveSpoutHelperPath(cfg.SpoutHelperPath)
	if err != nil {
		diagAutoCapture(logPath, "spout helper missing: path=%q err=%v", cfg.SpoutHelperPath, err)
		return SpoutCaptureResult{}, err
	}
	timeout := time.Duration(cfg.CaptureTimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return SpoutCaptureResult{}, err
	}
	tempOutputPath := outputPath + ".tmp"
	_ = os.Remove(tempOutputPath)
	cleanupTemp := true
	defer func() {
		if cleanupTemp {
			_ = os.Remove(tempOutputPath)
		}
	}()
	commandCtx, cancel := context.WithTimeout(ctx, timeout+5*time.Second)
	defer cancel()
	args := spoutCaptureArgs(cfg, tempOutputPath, timeout)
	diagAutoCapture(logPath, "spout capture begin: helper=%q args=%q output=%q temp_output=%q sender=%q auto_select=%t timeout_ms=%d debug_dir=%q debug_frames=%d os=%s", helper, strings.Join(args, " "), outputPath, tempOutputPath, cfg.SpoutSenderName, cfg.SpoutAutoSelect, timeout.Milliseconds(), cfg.DebugRecordingDirectory, cfg.DebugFrameCount, runtime.GOOS)
	cmd := exec.CommandContext(commandCtx, helper, args...) // #nosec G204 -- local helper path from config or release folder.
	hideSpoutHelperWindow(cmd)
	output, err := cmd.CombinedOutput()
	trimmed := trimCommandOutput(output)
	if commandCtx.Err() == context.DeadlineExceeded {
		return SpoutCaptureResult{}, fmt.Errorf("Spout取得がタイムアウトしました。VRChatでStream Cameraが起動しているか、sender設定を確認してください")
	}
	var result SpoutCaptureResult
	parseErr := json.Unmarshal(output, &result)
	if parseErr != nil {
		if err != nil {
			return SpoutCaptureResult{}, fmt.Errorf("Spout取得に失敗しました: %v %s", err, trimmed)
		}
		return SpoutCaptureResult{}, fmt.Errorf("Spout helperの取得結果JSONを解析できません: %w %s", parseErr, trimmed)
	}
	if err != nil {
		kind, message := classifySpoutCaptureFailure(result)
		message = appendSpoutDebugLocation(message, result)
		diagAutoCapture(logPath, "spout capture helper error: kind=%q code=%q frame_state=%q message=%q sender=%q width=%d height=%d frame=%d first_frame=%d last_received_frame=%d receive_attempts=%d receive_successes=%d frame_stats=%s debug_dir=%q debug_frames=%d senders=%d raw_output=%q", kind, result.Code, result.FrameState, message, result.SenderName, result.Width, result.Height, result.Frame, result.FirstFrame, result.LastReceivedFrame, result.ReceiveAttempts, result.ReceiveSuccesses, formatSpoutFrameStats(result.FrameStats), result.DebugDir, result.DebugFrames, len(result.Senders), trimmed)
		return result, fmt.Errorf("Spout取得に失敗しました: %s", message)
	}
	if !result.OK {
		kind, message := classifySpoutCaptureFailure(result)
		message = appendSpoutDebugLocation(message, result)
		diagAutoCapture(logPath, "spout capture helper rejected: kind=%q code=%q frame_state=%q message=%q sender=%q width=%d height=%d frame=%d first_frame=%d last_received_frame=%d receive_attempts=%d receive_successes=%d frame_stats=%s debug_dir=%q debug_frames=%d senders=%d", kind, result.Code, result.FrameState, message, result.SenderName, result.Width, result.Height, result.Frame, result.FirstFrame, result.LastReceivedFrame, result.ReceiveAttempts, result.ReceiveSuccesses, formatSpoutFrameStats(result.FrameStats), result.DebugDir, result.DebugFrames, len(result.Senders))
		return result, fmt.Errorf("Spout取得に失敗しました: %s", message)
	}
	if result.OutputPath == "" {
		result.OutputPath = tempOutputPath
	}
	stats, err := validateCapturedImage(tempOutputPath, nil)
	if err != nil {
		kind, message := classifyCapturedImageValidationFailure(stats, err)
		message = appendSpoutDebugLocation(message, result)
		diagAutoCapture(logPath, "spout capture invalid image: kind=%q output=%q temp_output=%q err=%v sender=%q width=%d height=%d frame=%d captured_at=%q debug_dir=%q debug_frames=%d stats_format=%q stats_width=%d stats_height=%d samples=%d mean=%.2f stddev=%.2f near_white=%.4f near_black=%.4f transparent=%.4f", kind, outputPath, tempOutputPath, err, result.SenderName, result.Width, result.Height, result.Frame, result.CapturedAt, result.DebugDir, result.DebugFrames, stats.Format, stats.Width, stats.Height, stats.Samples, stats.Mean, stats.Stddev, stats.NearWhiteRatio, stats.NearBlackRatio, stats.TransparentRatio)
		return result, fmt.Errorf("Spout取得に失敗しました: %s", message)
	}
	if err := os.Remove(outputPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, fmt.Errorf("取得画像の保存先を更新できません: %w", err)
	}
	if err := os.Rename(tempOutputPath, outputPath); err != nil {
		return result, fmt.Errorf("取得画像を確定できません: %w", err)
	}
	cleanupTemp = false
	result.OutputPath = outputPath
	diagAutoCapture(logPath, "spout capture success: output=%q temp_output=%q sender=%q width=%d height=%d frame=%d captured_at=%q stats_format=%q stats_width=%d stats_height=%d samples=%d mean=%.2f stddev=%.2f near_white=%.4f near_black=%.4f transparent=%.4f", outputPath, tempOutputPath, result.SenderName, result.Width, result.Height, result.Frame, result.CapturedAt, stats.Format, stats.Width, stats.Height, stats.Samples, stats.Mean, stats.Stddev, stats.NearWhiteRatio, stats.NearBlackRatio, stats.TransparentRatio)
	return result, nil
}

func spoutCaptureArgs(cfg AutoCaptureStreamConfig, outputPath string, timeout time.Duration) []string {
	args := []string{"--capture", "--output", outputPath, "--timeout-ms", fmt.Sprintf("%d", timeout.Milliseconds())}
	args = withSpoutSender(args, cfg)
	debugDir := strings.TrimSpace(cfg.DebugRecordingDirectory)
	if debugDir != "" {
		frames := cfg.DebugFrameCount
		if frames <= 0 {
			frames = 8
		}
		if frames > 120 {
			frames = 120
		}
		args = append(args, "--debug-dir", debugDir, "--debug-frames", fmt.Sprintf("%d", frames))
	}
	return args
}

func startSpoutCaptureSession(ctx context.Context, cfg AutoCaptureStreamConfig, outputDir string, logPath string) (*spoutCaptureSession, error) {
	helper, err := ResolveSpoutHelperPath(cfg.SpoutHelperPath)
	if err != nil {
		diagAutoCapture(logPath, "spout session helper missing: path=%q err=%v", cfg.SpoutHelperPath, err)
		return nil, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	outputDir = filepath.Clean(strings.TrimSpace(outputDir))
	if outputDir == "" || outputDir == "." {
		return nil, fmt.Errorf("Spout sessionの出力フォルダが不正です")
	}
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return nil, fmt.Errorf("Spout sessionの出力フォルダを作成できません: %w", err)
	}

	timeout := time.Duration(cfg.CaptureTimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	args := spoutCaptureSessionArgs(cfg, outputDir, timeout)
	commandCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(commandCtx, helper, args...) // #nosec G204 -- local helper path from config or release folder.
	hideSpoutHelperWindow(cmd)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("Spout sessionの入力を準備できません: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		return nil, fmt.Errorf("Spout sessionの出力を準備できません: %w", err)
	}
	stderr := &synchronizedBuffer{}
	cmd.Stderr = stderr
	session := &spoutCaptureSession{
		ctx:       commandCtx,
		cancel:    cancel,
		cmd:       cmd,
		stdin:     stdin,
		stderr:    stderr,
		outputDir: outputDir,
		logPath:   logPath,
	}

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		cancel()
		return nil, fmt.Errorf("Spout sessionを開始できません: %w", err)
	}
	session.responses = scanSpoutCaptureSessionResponses(commandCtx, stdout)
	diagAutoCapture(logPath, "spout session begin: helper=%q args=%q output_dir=%q sender=%q auto_select=%t timeout_ms=%d os=%s", helper, strings.Join(args, " "), outputDir, cfg.SpoutSenderName, cfg.SpoutAutoSelect, timeout.Milliseconds(), runtime.GOOS)

	readyCtx, readyCancel := context.WithTimeout(commandCtx, timeout+5*time.Second)
	defer readyCancel()
	ready, err := session.readResponse(readyCtx)
	if err != nil {
		session.Abort()
		return nil, fmt.Errorf("Spout sessionの準備完了を確認できません: %w%s", err, session.stderrSuffix())
	}
	if !ready.OK {
		session.Abort()
		return nil, fmt.Errorf("Spout sessionを開始できません: %s%s", spoutCaptureSessionMessage(ready), session.stderrSuffix())
	}
	if ready.Event != "ready" {
		session.Abort()
		return nil, fmt.Errorf("Spout sessionの最初の応答がreadyではありません: %q%s", ready.Event, session.stderrSuffix())
	}
	diagAutoCapture(logPath, "spout session ready: output_dir=%q sender=%q", outputDir, ready.SenderName)
	return session, nil
}

func spoutCaptureSessionArgs(cfg AutoCaptureStreamConfig, outputDir string, timeout time.Duration) []string {
	args := []string{"--capture-session", "--output-dir", outputDir, "--timeout-ms", fmt.Sprintf("%d", timeout.Milliseconds())}
	args = withSpoutSender(args, cfg)
	debugDir := strings.TrimSpace(cfg.DebugRecordingDirectory)
	if debugDir != "" {
		frames := cfg.DebugFrameCount
		if frames <= 0 {
			frames = 8
		}
		if frames > 120 {
			frames = 120
		}
		args = append(args, "--debug-dir", debugDir, "--debug-frames", fmt.Sprintf("%d", frames))
	}
	return args
}

func scanSpoutCaptureSessionResponses(ctx context.Context, reader io.Reader) <-chan spoutCaptureSessionRead {
	responses := make(chan spoutCaptureSessionRead, 8)
	go func() {
		defer close(responses)
		send := func(read spoutCaptureSessionRead) bool {
			select {
			case <-ctx.Done():
				return false
			case responses <- read:
				return true
			}
		}
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := append([]byte(nil), scanner.Bytes()...)
			var response spoutCaptureSessionResponse
			if err := json.Unmarshal(line, &response); err != nil {
				send(spoutCaptureSessionRead{err: fmt.Errorf("Spout session応答JSONを解析できません: %w %s", err, trimCommandOutput(line))})
				return
			}
			if !send(spoutCaptureSessionRead{response: response}) {
				return
			}
		}
		if err := scanner.Err(); err != nil {
			send(spoutCaptureSessionRead{err: fmt.Errorf("Spout session応答を読み取れません: %w", err)})
			return
		}
		send(spoutCaptureSessionRead{err: io.EOF})
	}()
	return responses
}

func (session *spoutCaptureSession) readResponse(ctx context.Context) (spoutCaptureSessionResponse, error) {
	if session == nil || session.responses == nil {
		return spoutCaptureSessionResponse{}, fmt.Errorf("Spout sessionが初期化されていません")
	}
	if ctx == nil {
		ctx = session.ctx
	}
	select {
	case <-ctx.Done():
		return spoutCaptureSessionResponse{}, ctx.Err()
	case read, ok := <-session.responses:
		if !ok {
			return spoutCaptureSessionResponse{}, io.EOF
		}
		return read.response, read.err
	}
}

func (session *spoutCaptureSession) Capture() (spoutCaptureSessionResponse, error) {
	if session == nil || session.finished {
		return spoutCaptureSessionResponse{}, fmt.Errorf("Spout sessionは終了しています")
	}
	if _, err := io.WriteString(session.stdin, "capture\n"); err != nil {
		session.Abort()
		return spoutCaptureSessionResponse{}, fmt.Errorf("Spout sessionへ撮影指示を送信できません: %w%s", err, session.stderrSuffix())
	}
	response, err := session.readResponse(session.ctx)
	if err != nil {
		session.Abort()
		return response, fmt.Errorf("Spout sessionの撮影応答を受信できません: %w%s", err, session.stderrSuffix())
	}
	if response.Event != "captured" {
		session.Abort()
		return response, fmt.Errorf("Spout sessionの撮影応答種別が不正です: %q%s", response.Event, session.stderrSuffix())
	}
	if !response.OK {
		diagAutoCapture(session.logPath, "spout session capture rejected: index=%d code=%q message=%q sender=%q frame=%d", response.Index, response.Code, response.Message, response.SenderName, response.Frame)
		return response, fmt.Errorf("Spout取得に失敗しました: %s", spoutCaptureSessionMessage(response))
	}
	diagAutoCapture(session.logPath, "spout session captured: index=%d sender=%q width=%d height=%d frame=%d captured_at=%q", response.Index, response.SenderName, response.Width, response.Height, response.Frame, response.CapturedAt)
	return response, nil
}

func (session *spoutCaptureSession) Finish() (map[int]SpoutCaptureResult, error) {
	written := make(map[int]SpoutCaptureResult)
	if session == nil || session.finished {
		return written, fmt.Errorf("Spout sessionは終了しています")
	}
	if _, err := io.WriteString(session.stdin, "finish\n"); err != nil {
		session.Abort()
		return written, fmt.Errorf("Spout sessionへ終了指示を送信できません: %w%s", err, session.stderrSuffix())
	}
	_ = session.stdin.Close()

	for {
		response, err := session.readResponse(session.ctx)
		if err != nil {
			session.Abort()
			return written, fmt.Errorf("Spout sessionの書き出し応答を受信できません: %w%s", err, session.stderrSuffix())
		}
		switch response.Event {
		case "written":
			if response.Index <= 0 {
				session.Abort()
				return written, fmt.Errorf("Spout sessionの書き出しindexが不正です: %d%s", response.Index, session.stderrSuffix())
			}
			written[response.Index] = response.SpoutCaptureResult
			diagAutoCapture(session.logPath, "spout session frame written: index=%d output=%q sender=%q width=%d height=%d frame=%d captured_at=%q", response.Index, response.OutputPath, response.SenderName, response.Width, response.Height, response.Frame, response.CapturedAt)
		case "complete":
			session.finished = true
			waitErr := session.wait()
			if session.cancel != nil {
				session.cancel()
			}
			if !response.OK {
				return written, fmt.Errorf("Spout sessionの画像書き出しに失敗しました: %s%s", spoutCaptureSessionMessage(response), session.stderrSuffix())
			}
			if waitErr != nil {
				return written, fmt.Errorf("Spout sessionが異常終了しました: %w%s", waitErr, session.stderrSuffix())
			}
			diagAutoCapture(session.logPath, "spout session complete: output_dir=%q count=%d requested=%d", session.outputDir, response.Count, response.Requested)
			return written, nil
		default:
			session.Abort()
			return written, fmt.Errorf("Spout sessionの書き出し応答種別が不正です: %q%s", response.Event, session.stderrSuffix())
		}
	}
}

func (session *spoutCaptureSession) Abort() {
	if session == nil || session.finished {
		return
	}
	session.finished = true
	if session.stdin != nil {
		_ = session.stdin.Close()
	}
	if session.cancel != nil {
		session.cancel()
	}
	if session.cmd != nil && session.cmd.Process != nil {
		_ = session.cmd.Process.Kill()
	}
	_ = session.wait()
	diagAutoCapture(session.logPath, "spout session aborted: output_dir=%q", session.outputDir)
}

func (session *spoutCaptureSession) wait() error {
	if session == nil || session.cmd == nil {
		return nil
	}
	session.waitOnce.Do(func() {
		session.waitErr = session.cmd.Wait()
	})
	return session.waitErr
}

func (session *spoutCaptureSession) stderrSuffix() string {
	if session == nil || session.stderr == nil {
		return ""
	}
	stderr := trimCommandOutput(session.stderr.Bytes())
	if stderr == "" {
		return ""
	}
	return " stderr: " + stderr
}

func spoutCaptureSessionMessage(response spoutCaptureSessionResponse) string {
	message := strings.TrimSpace(response.Message)
	if message != "" {
		return message
	}
	if response.Code != "" {
		return response.Code
	}
	return "Spout session helperが失敗を返しました。"
}

func installSpoutSessionFrame(outputDir string, index int, result SpoutCaptureResult, destination string, comparison *streamViewComparison) (SpoutCaptureResult, error) {
	if index <= 0 {
		return result, fmt.Errorf("Spout session frameのindexが不正です: %d", index)
	}
	if !result.OK {
		message := strings.TrimSpace(result.Message)
		if message == "" {
			message = strings.TrimSpace(result.Code)
		}
		if message == "" {
			message = "Spout session helperが画像を書き出せませんでした。"
		}
		return result, fmt.Errorf("Spout session frameの書き出しに失敗しました: %s", message)
	}
	outputDir = filepath.Clean(strings.TrimSpace(outputDir))
	if outputDir == "" || outputDir == "." {
		return result, fmt.Errorf("Spout session frameの出力フォルダが不正です")
	}
	expectedPath := filepath.Join(outputDir, fmt.Sprintf("frame-%04d.png", index))
	expectedAbs, err := filepath.Abs(expectedPath)
	if err != nil {
		return result, fmt.Errorf("Spout session frameの保存元を解決できません: %w", err)
	}
	outputDirAbs, err := filepath.Abs(outputDir)
	if err != nil {
		return result, fmt.Errorf("Spout sessionの出力フォルダを解決できません: %w", err)
	}
	rel, err := filepath.Rel(outputDirAbs, expectedAbs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return result, fmt.Errorf("Spout session frameの保存元がsessionフォルダ外です")
	}
	if reported := strings.TrimSpace(result.OutputPath); reported != "" {
		reportedAbs, err := filepath.Abs(filepath.Clean(reported))
		if err != nil {
			return result, fmt.Errorf("Spout session helperの出力パスを解決できません: %w", err)
		}
		pathsMatch := reportedAbs == expectedAbs
		if runtime.GOOS == "windows" {
			pathsMatch = strings.EqualFold(reportedAbs, expectedAbs)
		}
		if !pathsMatch {
			return result, fmt.Errorf("Spout session helperが予期しない出力パスを返しました: %q", result.OutputPath)
		}
	}
	info, err := os.Lstat(expectedAbs)
	if err != nil {
		return result, fmt.Errorf("Spout session frameを確認できません: %w", err)
	}
	if !info.Mode().IsRegular() {
		return result, fmt.Errorf("Spout session frameが通常ファイルではありません")
	}
	stats, err := validateCapturedImage(expectedAbs, comparison)
	if err != nil {
		kind, message := classifyCapturedImageValidationFailure(stats, err)
		message = appendSpoutDebugLocation(message, result)
		return result, fmt.Errorf("Spout取得に失敗しました (%s): %s", kind, message)
	}
	destination = filepath.Clean(strings.TrimSpace(destination))
	if destination == "" || destination == "." {
		return result, fmt.Errorf("Spout session frameの保存先が不正です")
	}
	destinationAbs, err := filepath.Abs(destination)
	if err != nil {
		return result, fmt.Errorf("Spout session frameの保存先を解決できません: %w", err)
	}
	samePath := destinationAbs == expectedAbs
	if runtime.GOOS == "windows" {
		samePath = strings.EqualFold(destinationAbs, expectedAbs)
	}
	if samePath {
		return result, fmt.Errorf("Spout session frameの保存元と保存先が同じです")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0755); err != nil {
		return result, fmt.Errorf("取得画像の保存先を作成できません: %w", err)
	}
	data, err := os.ReadFile(expectedAbs)
	if err != nil {
		return result, err
	}
	if err := writeNewAutoCaptureFile(destination, data); err != nil {
		return result, err
	}
	_ = os.Remove(expectedAbs)
	result.OutputPath = destination
	return result, nil
}

func appendSpoutDebugLocation(message string, result SpoutCaptureResult) string {
	if strings.TrimSpace(result.DebugDir) == "" {
		return message
	}
	return message + " debug保存先: " + result.DebugDir
}

func formatSpoutFrameStats(stats *SpoutFrameStats) string {
	if stats == nil {
		return "<none>"
	}
	return fmt.Sprintf("samples=%d mean=%.2f stddev=%.2f near_white=%.4f near_black=%.4f transparent=%.4f", stats.Samples, stats.Mean, stats.Stddev, stats.NearWhiteRatio, stats.NearBlackRatio, stats.TransparentRatio)
}

type spoutCaptureFailureKind string

const (
	spoutCaptureFailureKindUnknown          spoutCaptureFailureKind = "unknown"
	spoutCaptureFailureKindSenderMissing    spoutCaptureFailureKind = "sender_missing"
	spoutCaptureFailureKindSenderAmbiguous  spoutCaptureFailureKind = "sender_ambiguous"
	spoutCaptureFailureKindNoNewFrame       spoutCaptureFailureKind = "no_new_frame"
	spoutCaptureFailureKindReceiveStalled   spoutCaptureFailureKind = "receive_stalled"
	spoutCaptureFailureKindBlackFrame       spoutCaptureFailureKind = "black_frame"
	spoutCaptureFailureKindWhiteFrame       spoutCaptureFailureKind = "white_frame"
	spoutCaptureFailureKindTransparentFrame spoutCaptureFailureKind = "transparent_frame"
	spoutCaptureFailureKindInvalidImage     spoutCaptureFailureKind = "invalid_image"
)

func classifySpoutCaptureFailure(result SpoutCaptureResult) (spoutCaptureFailureKind, string) {
	code := strings.TrimSpace(result.Code)
	message := strings.TrimSpace(result.Message)
	switch code {
	case "sender_not_found":
		if message == "" {
			message = "Spout senderがありません。VRChatでStream Cameraを起動してください。"
		}
		return spoutCaptureFailureKindSenderMissing, message
	case "sender_ambiguous":
		if message == "" {
			message = "複数のSpout senderがあり自動選択できません。sender名を選択してください。"
		}
		return spoutCaptureFailureKindSenderAmbiguous, message
	case "capture_timeout", "capture_no_new_frame":
		if message == "" {
			message = "Spout senderは見つかりましたが、timeout内に新しいフレームを受信できませんでした。VRChat Stream Cameraが更新されているか確認してください。"
		}
		return spoutCaptureFailureKindNoNewFrame, message
	case "capture_receive_stalled":
		if message == "" {
			message = "Spout senderのフレーム番号は進みましたが、画像を受信できませんでした。VRChat Stream CameraとSpout受信状態を確認してください。"
		}
		return spoutCaptureFailureKindReceiveStalled, message
	case "capture_blank_frame":
		switch {
		case isLikelyTransparentSpoutFrame(result.FrameStats):
			if spoutSenderFrameDidNotAdvance(result) {
				return spoutCaptureFailureKindTransparentFrame, "Spout senderは見つかりフレーム受信も成功していますが、senderのframe番号が進まず、取得内容が全透明のままです。VRChat Stream CameraのSpoutをOFF/ONし、Stream Cameraを閉じて開き直してください。"
			}
			return spoutCaptureFailureKindTransparentFrame, "Spoutフレームは取得できましたが、ほぼ透明です。VRChat Stream Cameraの映像ではない可能性があります。"
		case isLikelyBlackSpoutFrame(result.FrameStats):
			return spoutCaptureFailureKindBlackFrame, "Spoutフレームは取得できましたが、ほぼ黒一色です。VRChat Stream Cameraの映像が黒くないか、初期フレームのまま更新されていないか確認してください。"
		case isLikelyWhiteSpoutFrame(result.FrameStats):
			return spoutCaptureFailureKindWhiteFrame, "Spoutフレームは取得できましたが、ほぼ白一色です。VRChat Stream Cameraの映像がまだ安定していない可能性があります。"
		default:
			if message == "" {
				message = "Spoutフレームは取得できましたが、有効な映像になりませんでした。VRChat Stream Cameraの映像が表示されているか確認してください。"
			}
			return spoutCaptureFailureKindUnknown, message
		}
	default:
		if message == "" {
			if code != "" {
				message = code
			} else {
				message = "Spout取得に失敗しました。"
			}
		}
		return spoutCaptureFailureKindUnknown, message
	}
}

func classifyCapturedImageValidationFailure(stats capturedImageStats, err error) (spoutCaptureFailureKind, string) {
	if err == nil {
		return spoutCaptureFailureKindUnknown, ""
	}
	switch {
	case stats.TransparentRatio > 0.99:
		return spoutCaptureFailureKindTransparentFrame, "取得画像がほぼ透明です。VRChat Stream Cameraの映像ではない可能性があります。"
	case stats.NearBlackRatio > 0.99 && stats.Stddev < 1.5:
		return spoutCaptureFailureKindBlackFrame, "取得画像がほぼ黒一色です。VRChat Stream Cameraの映像ではない可能性があります。"
	case stats.NearWhiteRatio > 0.99 && stats.Stddev < 1.5:
		return spoutCaptureFailureKindWhiteFrame, "取得画像がほぼ白一色です。VRChat Stream Cameraの映像ではない可能性があります。"
	default:
		return spoutCaptureFailureKindInvalidImage, err.Error()
	}
}

func isLikelyBlackSpoutFrame(stats *SpoutFrameStats) bool {
	return stats != nil && stats.NearBlackRatio > 0.99 && stats.Stddev < 1.5
}

func isLikelyWhiteSpoutFrame(stats *SpoutFrameStats) bool {
	return stats != nil && stats.NearWhiteRatio > 0.99 && stats.Stddev < 1.5
}

func isLikelyTransparentSpoutFrame(stats *SpoutFrameStats) bool {
	return stats != nil && stats.TransparentRatio > 0.99
}

func spoutSenderFrameDidNotAdvance(result SpoutCaptureResult) bool {
	return result.ReceiveSuccesses > 0 &&
		result.FirstFrame == result.Frame &&
		result.LastReceivedFrame == result.Frame
}

func validateCapturedImage(path string, comparison *streamViewComparison) (capturedImageStats, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path is generated by auto-capture output path.
	if err != nil {
		return capturedImageStats{}, fmt.Errorf("取得画像を読み込めません: %w", err)
	}
	if len(data) == 0 {
		return capturedImageStats{}, fmt.Errorf("取得画像が0バイトです")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return capturedImageStats{}, fmt.Errorf("取得画像を画像として解析できません: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return capturedImageStats{}, fmt.Errorf("取得画像の解像度が不正です: %dx%d", cfg.Width, cfg.Height)
	}
	if format != "png" && format != "jpeg" {
		return capturedImageStats{}, fmt.Errorf("取得画像形式が不正です: %s", format)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return capturedImageStats{}, fmt.Errorf("取得画像を画像としてデコードできません: %w", err)
	}
	stats := capturedImageStats{Format: format, Width: cfg.Width, Height: cfg.Height}
	bounds := img.Bounds()
	stepX := 1
	stepY := 1
	maxSamples := 16384
	if pixels := bounds.Dx() * bounds.Dy(); pixels > maxSamples {
		for (bounds.Dx()/stepX)*(bounds.Dy()/stepY) > maxSamples {
			if bounds.Dx()/stepX >= bounds.Dy()/stepY {
				stepX++
			} else {
				stepY++
			}
		}
	}
	var sum float64
	var sumSq float64
	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			r, g, b, a := img.At(x, y).RGBA()
			luma := (0.2126*float64(r>>8) + 0.7152*float64(g>>8) + 0.0722*float64(b>>8))
			alpha := float64(a >> 8)
			sum += luma
			sumSq += luma * luma
			if luma >= 250 && alpha >= 250 {
				stats.NearWhiteRatio++
			}
			if luma <= 5 && alpha >= 250 {
				stats.NearBlackRatio++
			}
			if alpha <= 5 {
				stats.TransparentRatio++
			}
			stats.Samples++
		}
	}
	if stats.Samples == 0 {
		return stats, fmt.Errorf("取得画像からサンプルを取得できません")
	}
	samples := float64(stats.Samples)
	stats.Mean = sum / samples
	variance := (sumSq / samples) - (stats.Mean * stats.Mean)
	if variance < 0 {
		variance = 0
	}
	stats.Stddev = math.Sqrt(variance)
	stats.NearWhiteRatio /= samples
	stats.NearBlackRatio /= samples
	stats.TransparentRatio /= samples
	if stats.TransparentRatio > 0.99 {
		return stats, fmt.Errorf("取得画像がほぼ透明です")
	}
	if stats.NearWhiteRatio > 0.99 && stats.Stddev < 1.5 {
		return stats, fmt.Errorf("取得画像がほぼ白一色です。VRChat Stream Cameraの映像ではない可能性があります")
	}
	if stats.NearBlackRatio > 0.99 && stats.Stddev < 1.5 {
		return stats, fmt.Errorf("取得画像がほぼ黒一色です。VRChat Stream Cameraの映像ではない可能性があります")
	}
	comparison.observe(img)
	return stats, nil
}

func trimCommandOutput(output []byte) string {
	trimmed := strings.TrimSpace(string(output))
	if len(trimmed) > 2000 {
		trimmed = trimmed[len(trimmed)-2000:]
	}
	return trimmed
}

// Never replace an existing photo, even with a constant filename template.
func writeNewAutoCaptureFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, privateFileMode)
	if err != nil {
		return fmt.Errorf("自動撮影画像を新規保存できません（既存ファイルは上書きしません）: %w", err)
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	return nil
}
