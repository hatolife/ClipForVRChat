package appcore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const CollagePathDuration = 60 * time.Second

// VRChat's CameraPaths format uses capitalized vector components.
type dollyVector struct{ X, Y, Z float64 }
type dollyPoint struct {
	IsLocal                                 bool
	Position, Rotation                      dollyVector
	Zoom, Exposure, FocalDistance, Aperture float64
	Duration, Speed                         float64
	Index, PathIndex                        int
}

func collagePoints(views []CameraViewConfig, ids []string) ([]dollyPoint, error) {
	if len(ids) < 2 || len(ids) > 7 {
		return nil, fmt.Errorf("枠数は2〜7です")
	}
	byID := make(map[string]CameraViewConfig)
	for _, v := range views {
		if _, exists := byID[v.ID]; exists {
			return nil, fmt.Errorf("構図IDが重複しています")
		}
		byID[v.ID] = v
	}
	seen := map[string]bool{}
	var points []dollyPoint
	for i, id := range ids {
		v, ok := byID[id]
		if !ok || id == "" {
			return nil, fmt.Errorf("枠%dの構図を選択して設定を保存してください", i+1)
		}
		if seen[id] {
			continue
		}
		if len(seen) >= 4 {
			return nil, fmt.Errorf("VRChatのDollyで同時に配信できるのは4視点までです。5視点以上は順次撮影を使ってください")
		}
		if v.CoordinateSpace != "world" && v.CoordinateSpace != "player_local" {
			return nil, fmt.Errorf("枠%dの座標系は使用できません", i+1)
		}
		p := dollyPoint{
			IsLocal:  v.CoordinateSpace == "player_local",
			Position: dollyVector(v.Pose.Position), Rotation: dollyVector(v.Pose.Rotation),
			Zoom: userCameraZoomDefault, Exposure: userCameraExposureDefault, FocalDistance: 1.5, Aperture: 15,
			Duration: CollagePathDuration.Seconds(), Speed: 3, Index: -1, PathIndex: len(seen),
		}
		if v.Zoom != nil {
			p.Zoom = *v.Zoom
		}
		if v.Exposure != nil {
			p.Exposure = *v.Exposure
		}
		if v.FocalDistance != nil {
			p.FocalDistance = *v.FocalDistance
		}
		if v.Aperture != nil {
			p.Aperture = *v.Aperture
		}
		// Two identical points form a stationary, playable time-based path.
		points = append(points, p, p)
		seen[id] = true
	}
	return points, nil
}

type DollySetup struct {
	// Use an acknowledged Dolly move instead of entering camera flight.
	// A Pose message can force the user's anchor back to World even if
	// Flying is immediately disabled. Lock controls a separate setting.
	PreserveAnchor  bool              `json:"-"`
	ParkingPose     *CameraPoseConfig `json:"-"`
	ParkingSentAt   time.Time         `json:"-"`
	FlyingOffSentAt time.Time         `json:"-"`
	ParkingBefore   uint64            `json:"-"`
	FlyingOffBefore uint64            `json:"-"`
	ParkingMiss     float64           `json:"-"`
	AlternatePark   bool              `json:"-"`
	DollyMove       bool              `json:"-"`
	parkingPath     bool
	DefaultPark     bool `json:"-"`
	verticalDrop    float64
	resolvePark     func() *CameraPoseConfig
	feedback        CameraFeedback
	parkingLog      string
	Path            string            `json:"path"`
	Backup          string            `json:"backup"`
	Count           int               `json:"count"`
	Warning         string            `json:"warning"`
	Basis           *CameraPoseConfig `json:"basis,omitempty"`
	// The playback reached its target and we received both stop replies.
	// This does not confirm the position after stopping.
	DollyStoppedAfterArrival bool `json:"-"`
	// Only a scheduled fixed camera can retain a verified stationary path.
	HoldInterval time.Duration `json:"-"`
	DollyHeld    bool          `json:"-"`
}

// Resolve the body position after the stop, optional export and path import.
// The player may have moved since the last shot.
func (s *DollySetup) SetParkingTarget(resolve func() *CameraPoseConfig, idle AutoCaptureIdleConfig, feedback CameraFeedback, logPath string) {
	s.resolvePark, s.feedback, s.parkingLog = resolve, feedback, logPath
	s.verticalDrop = verticalParkingDrop(idle)
}

func WriteCollageDolly(dir string, views []CameraViewConfig, ids []string) (DollySetup, error) {
	points, err := collagePoints(views, ids)
	if err != nil {
		return DollySetup{}, err
	}
	return writeDollyPoints(dir, points, len(points)/2)
}

func writeDollyPoints(dir string, points []dollyPoint, count int) (DollySetup, error) {
	data, err := json.MarshalIndent(points, "", "  ")
	if err != nil {
		return DollySetup{}, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return DollySetup{}, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return DollySetup{}, err
	}
	f, err := os.CreateTemp(dir, "ClipForVRChat-Dolly-*.json")
	if err != nil {
		return DollySetup{}, err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return DollySetup{}, err
	}
	if closeErr != nil {
		return DollySetup{}, closeErr
	}
	return DollySetup{Path: f.Name(), Count: count}, nil
}

func localDollyClient(cfg AutoCaptureOSCConfig) (*oscClient, error) {
	host := strings.TrimSpace(cfg.Host)
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	if !net.ParseIP(host).IsLoopback() {
		return nil, fmt.Errorf("Dollyの自動設定には同じPCのVRChat（127.0.0.1）が必要です")
	}
	c := &oscClient{host: host, port: cfg.SendPort}
	return c, c.open()
}

func SetCollagePlayback(cfg AutoCaptureOSCConfig, playing bool) error {
	c, err := localDollyClient(cfg)
	if err != nil {
		return err
	}
	defer c.close()
	return c.sendBool("/dolly/Play", playing)
}

// A nil export channel is an explicit user choice for an empty or already saved Dolly.
func StartCollageDolly(ctx context.Context, cfg AutoCaptureOSCConfig, setup *DollySetup, exports <-chan string) error {
	return startCollageDolly(ctx, cfg, setup, exports, nil)
}

// Start records the position sequence immediately before Play. A loopback
// reply can arrive before the send call returns.
func (s *DollyShot) Start(ctx context.Context, cfg AutoCaptureOSCConfig, setup *DollySetup, exports <-chan string) error {
	return startCollageDolly(ctx, cfg, setup, exports, s.markPlay)
}

func (s *DollyShot) markPlay() {
	s.shiftAtPlay = s.playerShift()
	s.FirstPlayedAt, s.firstBefore = s.Camera.mark()
}

func startCollageDolly(ctx context.Context, cfg AutoCaptureOSCConfig, setup *DollySetup, exports <-chan string, beforePlay func()) error {
	c, err := localDollyClient(cfg)
	if err != nil {
		return err
	}
	defer c.close()
	if err = stopAndBackupDolly(ctx, c, setup, exports); err != nil {
		return err
	}
	if err = c.sendInt("/usercamera/Mode", 2); err != nil {
		return err
	}
	if !sleepContext(ctx, 300*time.Millisecond) {
		return ctx.Err()
	}
	if err = c.sendBool("/usercamera/Streaming", true); err != nil {
		return err
	}
	if !sleepContext(ctx, 300*time.Millisecond) {
		return ctx.Err()
	}
	// A previous photo view may have left LookAtMe enabled. Keep fixed paths
	// at the requested angle and avoid smoothing the jump to the first point.
	if err = c.sendBool("/usercamera/DollyPathsStayVisible", false); err != nil {
		return err
	}
	if err = c.sendBool("/usercamera/LookAtMe", false); err != nil {
		return err
	}
	if err = c.sendBool("/usercamera/SmoothMovement", false); err != nil {
		return err
	}
	if err = c.sendFloat("/usercamera/SmoothingStrength", 0.1); err != nil {
		return err
	}
	if err = c.sendString("/dolly/Import", setup.Path); err != nil {
		return err
	}
	if !sleepContext(ctx, 800*time.Millisecond) {
		return ctx.Err()
	}
	if beforePlay != nil {
		beforePlay()
	}
	return c.sendBool("/dolly/Play", true)
}

// Reload only our current generated path. The first preparation has already
// backed up the original route and configured the stream camera.
func ReloadCollageDolly(ctx context.Context, cfg AutoCaptureOSCConfig, path string) error {
	return reloadDolly(ctx, cfg, path, dollyReload{})
}

// ReloadAfterMove starts a new evidence window only when the world-space
// targets have changed. Stop/import may themselves trigger pose replies.
func (s *DollyShot) ReloadAfterMove(ctx context.Context, cfg AutoCaptureOSCConfig, quick bool) error {
	s.rebased = true
	return reloadDolly(ctx, cfg, s.FirstPath, dollyReload{fast: quick, beforePlay: s.markPlay})
}

type dollyReload struct {
	fast       bool
	beforePlay func()
	marker     *CameraFeedback
}

// On busy clients Play and the new body position can arrive in
// different frames. Recheck both after the minimum wait without
// extending the normal stop budget or sending another OSC message.
func (opts dollyReload) waitForStop(ctx context.Context, previous cameraMove) error {
	const normalStop = 200 * time.Millisecond
	if !opts.fast || opts.marker != nil && previous.sent.IsZero() {
		sleepContext(ctx, normalStop)
		return ctx.Err()
	}
	deadline := time.Now().Add(normalStop)
	if !sleepContext(ctx, fastDollyStop) || opts.marker == nil {
		return ctx.Err()
	}
	for ctx.Err() == nil && !opts.marker.markerStopped(previous) {
		left := time.Until(deadline)
		if left <= 0 || !sleepContext(ctx, min(left, 5*time.Millisecond)) {
			break
		}
	}
	return ctx.Err()
}

func reloadDolly(ctx context.Context, cfg AutoCaptureOSCConfig, path string, opts dollyReload) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c, err := localDollyClient(cfg)
	if err != nil {
		return err
	}
	defer c.close()
	importWait := 800 * time.Millisecond
	if opts.fast {
		importWait = fastDollyImport
	}
	var previous cameraMove
	if opts.fast && opts.marker != nil {
		previous = opts.marker.beforeMarkerStop()
	}
	if err = c.sendBool("/dolly/Play", false); err != nil {
		return err
	}
	if err = opts.waitForStop(ctx, previous); err != nil {
		return err
	}
	if err = c.sendString("/dolly/Import", path); err != nil {
		return err
	}
	if !sleepContext(ctx, importWait) {
		return ctx.Err()
	}
	if opts.beforePlay != nil {
		opts.beforePlay()
	}
	return c.sendBool("/dolly/Play", true)
}

// VRChat may return file:///C:/... rather than an OS path. Decode once,
// then apply the same local directory and filename checks as for plain paths.
func localDollyExportPath(raw string) string {
	if !strings.HasPrefix(raw, "file:") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(raw, "file:///") || u.Host != "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") ||
		strings.ContainsAny(u.Path, "\\\x00") || path.Clean(u.Path) != u.Path {
		return ""
	}
	p := u.Path
	if len(p) >= 4 && p[0] == '/' && p[2:4] == ":/" {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}

func backupDolly(path string, setup *DollySetup) error {
	return backupDollySince(path, setup, time.Time{})
}

func backupDollySince(path string, setup *DollySetup, start time.Time) error {
	path = localDollyExportPath(path)
	// Only accept an export from the local VRChat CameraPaths directory.
	dir := filepath.Dir(path)
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") ||
		!strings.EqualFold(filepath.Base(dir), "CameraPaths") ||
		!strings.EqualFold(filepath.Base(filepath.Dir(dir)), "VRChat") ||
		!strings.HasPrefix(filepath.Base(path), "VRChat_CameraPath_") ||
		!strings.EqualFold(filepath.Ext(path), ".json") {
		return fmt.Errorf("VRChatのCameraPathsファイルを確認できません")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8<<20 {
		return fmt.Errorf("書き出しファイルを確認できません")
	}
	if !start.IsZero() && (info.ModTime().Before(start.Add(-time.Second)) || info.ModTime().After(time.Now().Add(time.Second))) {
		return fmt.Errorf("今回のDolly書き出しファイルを確認できません")
	}
	data, err := os.ReadFile(path)
	var points []json.RawMessage
	if err != nil || json.Unmarshal(data, &points) != nil || points == nil {
		return fmt.Errorf("書き出しJSONを確認できません")
	}
	backup := strings.TrimSuffix(setup.Path, ".json") + ".backup.json"
	f, err := os.OpenFile(backup, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	setup.Backup = backup
	return nil
}

func stopAndBackupDolly(ctx context.Context, c *oscClient, setup *DollySetup, exports <-chan string) error {
	if err := c.sendBool("/dolly/Play", false); err != nil {
		return err
	}
	if !sleepContext(ctx, 200*time.Millisecond) {
		return ctx.Err()
	}
	if exports != nil {
		if err := c.send("/dolly/Export", ",", func(b []byte) []byte { return b }); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
			return fmt.Errorf("Dollyの書き出し応答がなく、置換を中止しました。OSC受信設定を確認してください")
		case path := <-exports:
			if err := backupDolly(path, setup); err != nil {
				return fmt.Errorf("既存Dollyの退避に失敗したため置換を中止しました: %w", err)
			}
		}
	}
	return nil
}

const CollageParkingY = -100
const cameraTrackingReleaseDelay = 100 * time.Millisecond
const cameraPoseSettleBeforeFlyingOff = 150 * time.Millisecond

// VRChat exposes import, but no delete command. Park both points on a
// single local path below the player. Never play the parking path.
func WriteParkingDolly(dir string) (DollySetup, error) {
	v := CameraViewConfig{ID: "park", CoordinateSpace: "player_local"}
	v.Pose.Position.Y = CollageParkingY
	park, err := WriteCollageDolly(dir, []CameraViewConfig{v}, []string{v.ID, v.ID})
	park.parkingPath = err == nil
	return park, err
}

func ParkCollageDolly(ctx context.Context, cfg AutoCaptureOSCConfig, setup *DollySetup, exports <-chan string) error {
	c, err := localDollyClient(cfg)
	if err != nil {
		return err
	}
	defer c.close()
	stopping := time.Now()
	if err = stopAndBackupDolly(ctx, c, setup, exports); err != nil {
		return err
	}
	// Preserve the active camera and Spout session. Even Mode 0 alone
	// can unregister senders that Streaming=true may fail to restore.
	hide := c.sendBool("/usercamera/DollyPathsStayVisible", false)
	stationary := prepareParkingMotion(*c)
	load := c.sendString("/dolly/Import", setup.Path)
	// Allow time for the asynchronous import before moving the camera itself.
	if load == nil {
		time.Sleep(650 * time.Millisecond)
	} else {
		time.Sleep(cameraTrackingReleaseDelay)
	}
	if setup.resolvePark != nil {
		setup.ParkingPose = setup.resolvePark()
	}
	pose := parkingPoseOrDefault(setup.ParkingPose)
	setup.DefaultPark = setup.resolvePark != nil && setup.ParkingPose == nil
	setup.ParkingMiss, setup.AlternatePark, setup.DollyMove = 0, false, false
	setup.DollyStoppedAfterArrival, setup.DollyHeld = false, false
	command := setup.feedback.beginMove(pose)
	if setup.ParkingPose != nil {
		command.verticalDrop = setup.verticalDrop
	}
	setup.ParkingSentAt, setup.ParkingBefore = command.sent, command.before
	var move error
	if setup.PreserveAnchor {
		if load == nil && stationary == nil && hide == nil && setup.needDollyMove(stopping, command) {
			var final cameraMove
			final, move = setup.moveWithDolly(*c, command)
			setup.ParkingSentAt, setup.ParkingBefore = final.sent, final.before
		}
	} else if move = sendCollageParkingPose(*c, &pose); move == nil {
		var final cameraMove
		final, setup.ParkingMiss, setup.AlternatePark, move = setup.feedback.correctParking(*c, command, setup.parkingLog)
		if move == nil && load == nil && stationary == nil && hide == nil && setup.needDollyMove(stopping, final) {
			final, move = setup.moveWithDolly(*c, final)
		}
		setup.ParkingSentAt, setup.ParkingBefore, setup.ParkingPose = final.sent, final.before, &final.pose
	}
	setup.FlyingOffSentAt, setup.FlyingOffBefore = setup.feedback.mark()
	flyingOff := c.sendBool("/usercamera/Flying", false)
	if flyingOff != nil && setup.DollyHeld {
		setup.DollyHeld = false
		return errors.Join(flyingOff, c.sendBool("/dolly/Play", false))
	}
	return errors.Join(hide, stationary, load, move, flyingOff)
}

// Some VRChat sessions continue streaming and replying to Flying while
// ignoring Pose. Never start a path on a silent client, on an unverified
// stop, or when there is no world-space destination to send.
func (s *DollySetup) needDollyMove(stopping time.Time, move cameraMove) bool {
	f := s.feedback
	if !s.parkingPath || s.DefaultPark || s.ParkingPose == nil || f.Pose == nil || f.DollyStoppedSince == nil || !f.DollyStoppedSince(stopping) {
		return false
	}
	if got, ok := f.positionAfter(move); ok {
		return cameraDistance(got, move.pose.Position) > .5
	}
	// A stationary camera may have already reached the target and sent
	// no new position. A recent matching sample is enough to avoid replay,
	// but is not reported to the user as this operation's confirmation.
	got, at, _ := f.Pose()
	return at.IsZero() || time.Since(at) > 2*time.Second || cameraDistance(got.Position, move.pose.Position) > .5
}

// Match a position while the parking path is still playing. Once stopped,
// the last pose may already be the previous handheld position.
func (f CameraFeedback) parkingArrived(move cameraMove) bool {
	got, ok := f.positionAfter(move)
	return ok && cameraDistance(got, move.pose.Position) <= .05
}

// A stationary world-space route can keep the body out of sight without
// switching the anchor to World. Normally restore the inactive local path.
func (s *DollySetup) moveWithDolly(c oscClient, target cameraMove) (cameraMove, error) {
	v := CameraViewConfig{ID: "park-body", CoordinateSpace: "world", Pose: target.pose}
	points, err := collagePoints([]CameraViewConfig{v}, []string{v.ID, v.ID})
	if err != nil {
		return target, err
	}
	// Without looping, reaching the end returns the camera to the hand.
	// Cover the interval plus one normal path for setup and scheduling
	// delays. Never restart playback to extend a user-stopped route.
	if s.PreserveAnchor && s.HoldInterval > 0 {
		for i := range points {
			points[i].Duration += s.HoldInterval.Seconds()
		}
	}
	route, err := writeDollyPoints(filepath.Dir(s.Path), points, 1)
	if err != nil {
		return target, err
	}
	defer os.Remove(route.Path)
	if err = c.sendString("/dolly/Import", route.Path); err != nil {
		return target, err
	}
	time.Sleep(650 * time.Millisecond)
	start := s.feedback.beginMove(target.pose)
	play := c.sendBool("/dolly/Play", true)
	if play == nil {
		s.DollyMove = true
		time.Sleep(260 * time.Millisecond)
	}
	// Reaching the target during playback does not prove the camera stayed
	// there. A stop can return the body to its previous handheld position.
	reached := play == nil && s.feedback.parkingArrived(start)
	if confirmed := s.feedback.DollyPlayConfirmedSince; reached && s.PreserveAnchor && s.HoldInterval > 0 && confirmed != nil && confirmed(start.sent) {
		s.DollyHeld = true
		s.feedback.logParkingResult(s.parkingLog, start)
		return start, nil
	}
	stopped := s.feedback.beginMove(target.pose)
	stop := c.sendBool("/dolly/Play", false)
	time.Sleep(200 * time.Millisecond)
	restore := c.sendString("/dolly/Import", s.Path)
	if restore == nil {
		time.Sleep(650 * time.Millisecond)
	}
	if play == nil {
		// A stop can both echo the command and later send a second
		// notification. Only skip the remaining arrival wait if we saw
		// the destination before the stop and both replies afterwards.
		confirmed := s.feedback.DollyStopConfirmedSince
		s.DollyStoppedAfterArrival = reached && stop == nil && confirmed != nil && confirmed(stopped.sent)
		if !s.DollyStoppedAfterArrival {
			_ = s.feedback.waitDollyPosition(context.Background(), start, time.Time{}, s.parkingLog)
		}
		s.feedback.logParkingResult(s.parkingLog, stopped)
	}
	return stopped, errors.Join(play, stop, restore)
}

// A pose in the same VRChat frame as LookAtMe=false can retain the old
// tracking rotation. Callers allow a frame boundary before sending the pose.
func prepareParkingMotion(c oscClient) error {
	return errors.Join(
		c.sendBool("/usercamera/Lock", false),
		c.sendBool("/usercamera/LookAtMe", false),
		c.sendBool("/usercamera/SmoothMovement", false),
	)
}

func parkingPoseOrDefault(resolved *CameraPoseConfig) CameraPoseConfig {
	if resolved != nil {
		return *resolved
	}
	return CameraPoseConfig{Position: CameraVector3Config{Y: CollageParkingY}}
}

func sendCollageParkingPose(c oscClient, resolved *CameraPoseConfig) error {
	pose := parkingPoseOrDefault(resolved)
	return c.sendFloats("/usercamera/Pose", []float32{
		float32(pose.Position.X), float32(pose.Position.Y), float32(pose.Position.Z),
		float32(pose.Rotation.X), float32(pose.Rotation.Y), float32(pose.Rotation.Z),
	})
}
