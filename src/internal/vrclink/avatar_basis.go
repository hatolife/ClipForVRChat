package vrclink

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

type avatarOSCBasisState struct {
	Source     string
	Status     string
	Pose       appcore.CameraPoseConfig
	UpdatedAt  time.Time
	UpdatedBy  string
	LastError  string
	ResolvedAt time.Time
}

// PlayerBasisSnapshot はプレイヤーの基準位置と、その取得状況を表す。
type PlayerBasisSnapshot struct {
	Source              string                   `json:"source"`
	Status              string                   `json:"status"`
	Configured          bool                     `json:"configured"`
	Fresh               bool                     `json:"fresh"`
	AutoFallback        bool                     `json:"autoFallback"`
	UpdatedAt           string                   `json:"updatedAt,omitempty"`
	AgeMS               int64                    `json:"ageMs"`
	Error               string                   `json:"error,omitempty"`
	Pose                appcore.CameraPoseConfig `json:"pose"`
	ParameterPrefix     string                   `json:"parameterPrefix,omitempty"`
	RawSampleCount      int                      `json:"rawSampleCount"`
	LastReceivedAddress string                   `json:"lastReceivedAddress,omitempty"`
	LastReceivedAt      string                   `json:"lastReceivedAt,omitempty"`
}

func (l *Link) latestPlayerLocalBasisLocked(cfg appcore.Config, now time.Time) PlayerBasisSnapshot {
	cfg.Normalize()
	source := normalizePlayerLocalBasisSource(cfg.AutoCapture.PlayerLocal.BasisSource)
	if source != "avatar_osc" {
		if !cfg.AutoCapture.PlayerLocal.Calibrated {
			return PlayerBasisSnapshot{
				Source:     "manual",
				Status:     "missing",
				Configured: false,
				Fresh:      false,
				Error:      "プレイヤー基準位置が未設定です。いまのカメラ位置をプレイヤー基準として保存してください",
			}
		}
		updatedAt := strings.TrimSpace(cfg.AutoCapture.PlayerLocal.UpdatedAt)
		snapshot := PlayerBasisSnapshot{
			Source:     "manual",
			Status:     "ready",
			Configured: true,
			Fresh:      true,
			UpdatedAt:  updatedAt,
			Pose:       cfg.AutoCapture.PlayerLocal.BasisPose,
		}
		if updatedAt == "" {
			snapshot.UpdatedAt = now.Format(time.RFC3339Nano)
		}
		return snapshot
	}
	snapshot := l.latestAvatarOSCBasisSnapshotLocked(cfg, now)
	if snapshot.Source == "" {
		snapshot.Source = "avatar_osc"
	}
	return snapshot
}

func (l *Link) freshPlayerLocalBasisLocked(cfg appcore.Config) (appcore.CameraPoseConfig, error) {
	snapshot := l.latestPlayerLocalBasisLocked(cfg, time.Now())
	if snapshot.Source == "manual" {
		if !snapshot.Configured {
			return appcore.CameraPoseConfig{}, fmt.Errorf("プレイヤー基準位置が未設定のため、player_local構図を撮影できません。いまのカメラ位置をプレイヤー基準として保存してください")
		}
		return snapshot.Pose, nil
	}
	if snapshot.Status != "ready" || !snapshot.Fresh {
		if snapshot.Error != "" {
			return appcore.CameraPoseConfig{}, fmt.Errorf("%s", snapshot.Error)
		}
		if snapshot.Status == "stale" {
			return appcore.CameraPoseConfig{}, fmt.Errorf("avatar OSC basisが古いです。専用アバターギミックをVRChatで有効にして新しいOSC値を受信してから撮影してください")
		}
		return appcore.CameraPoseConfig{}, fmt.Errorf("avatar OSC basisがまだ受信されていません。専用アバターギミックを有効にしたアバターを使用し、/avatar/parameters 送信を確認してください")
	}
	return snapshot.Pose, nil
}

func (l *Link) latestAvatarOSCBasisSnapshotLocked(cfg appcore.Config, now time.Time) PlayerBasisSnapshot {
	cfg.Normalize()
	l.resetAvatarOSCSessionIfContextChangedLocked(cfg, now)
	fallbackAfter := avatarBeaconAutoFallbackAfter(cfg)
	parameterPrefix := canonicalAvatarOSCBasisAddress(cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix)
	if parameterPrefix == "" {
		parameterPrefix = "avatar_beacon"
	}
	lastAddress, lastReceivedAt := latestAvatarOSCParameterSample(l.avatarOSCBasisSamples)
	_, basisLastReceivedAt := l.latestAvatarOSCBasisParameterSampleLocked(cfg)
	if l.avatarOSCContextAt.IsZero() {
		l.avatarOSCContextAt = now
	}
	snapshot := PlayerBasisSnapshot{
		Source:              "avatar_osc",
		Configured:          true,
		Status:              "missing",
		ParameterPrefix:     parameterPrefix,
		RawSampleCount:      len(l.avatarOSCBasisSamples),
		LastReceivedAddress: lastAddress,
	}
	if !lastReceivedAt.IsZero() {
		snapshot.LastReceivedAt = lastReceivedAt.Format(time.RFC3339Nano)
	}
	sample, scheme, ok, err := l.buildAvatarOSCBasisSampleLocked(cfg)
	if !ok {
		if !basisLastReceivedAt.IsZero() {
			snapshot.AutoFallback = false
		} else {
			snapshot.AutoFallback = now.Sub(l.avatarOSCContextAt) >= fallbackAfter
			snapshot.AgeMS = now.Sub(l.avatarOSCContextAt).Milliseconds()
		}
	} else {
		age := now.Sub(sample.ReceivedAt)
		snapshot.AutoFallback = false
		if sample.ReceivedAt.IsZero() {
			snapshot.AutoFallback = now.Sub(l.avatarOSCContextAt) >= fallbackAfter
		}
		if age > time.Duration(cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec)*time.Second {
			cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = int(age/time.Second) + 1
		}
	}
	if !ok {
		if err != nil {
			lower := strings.ToLower(err.Error())
			switch {
			case strings.Contains(lower, "partial"):
				snapshot.Status = "partial"
			case strings.Contains(lower, "missing"):
				snapshot.Status = "missing"
			default:
				snapshot.Status = "invalid"
			}
			snapshot.Error = err.Error()
		} else {
			snapshot.Error = "avatar OSC parameterをまだ受信していません。VRChatのOSCを有効にし、AvatarBeacon導入済みアバターで avatar_beacon/coord/* / avatar_beacon/forward/* が送信されるか確認してください"
		}
		snapshot.Pose = l.latestAvatarOSCBasis.Pose
		if !l.latestAvatarOSCBasis.UpdatedAt.IsZero() {
			snapshot.UpdatedAt = l.latestAvatarOSCBasis.UpdatedAt.Format(time.RFC3339Nano)
			snapshot.AgeMS = now.Sub(l.latestAvatarOSCBasis.UpdatedAt).Milliseconds()
		}
		return snapshot
	}
	avatarOSCCfg := cfg.AutoCapture
	avatarOSCCfg.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	pose, err := appcore.ResolvePlayerLocalBasisPose(avatarOSCCfg, sample, now)
	// World transitions can reset all six main parameters to zero.
	if err == nil && strings.HasSuffix(scheme, "_main") && !avatarPositionWithinRange(pose.Position, avatarOSCCfg.PlayerLocal.AvatarOSC.PositionScale) {
		err = fmt.Errorf("AvatarBeaconの座標が送信範囲の端にあります。ワールドの読み込み後にもう一度お試しください")
	}
	snapshot.Pose = pose
	snapshot.UpdatedAt = sample.ReceivedAt.Format(time.RFC3339Nano)
	snapshot.AgeMS = now.Sub(sample.ReceivedAt).Milliseconds()
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "stale") {
			snapshot.Status = "stale"
			snapshot.Error = avatarOSCBasisStaleError(snapshot, cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec, avatarOSCBasisAddressAffectsBasis(snapshot.LastReceivedAddress, cfg))
			return snapshot
		} else if strings.Contains(strings.ToLower(err.Error()), "partial") {
			snapshot.Status = "partial"
		} else {
			snapshot.Status = "invalid"
		}
		snapshot.Error = err.Error()
		return snapshot
	}
	snapshot.Status = "ready"
	snapshot.Fresh = true
	if scheme != "" {
		snapshot.Error = ""
	}
	return snapshot
}

func avatarOSCBasisStaleError(snapshot PlayerBasisSnapshot, freshnessSec int, lastReceivedAffectsBasis bool) string {
	age := "不明"
	if snapshot.AgeMS > 0 {
		age = fmt.Sprintf("%.1f秒", float64(snapshot.AgeMS)/1000)
	}
	if freshnessSec <= 0 {
		freshnessSec = appcore.DefaultConfig().AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec
	}
	message := fmt.Sprintf("AvatarBeaconの avatar_beacon/coord/* / avatar_beacon/forward/* が更新されていません。basis age=%s / freshness=%d秒です。AvatarBeacon導入アバターを選び直し、VRChatのOSC Reset Config後にアバターを再読み込みし、Avatar Dynamics Contact / Avatar Interactionsが有効か確認してください。", age, freshnessSec)
	if snapshot.LastReceivedAddress == "" {
		return message
	}
	if lastReceivedAffectsBasis {
		return message + fmt.Sprintf(" 最後に受信したbasis parameter: %s", snapshot.LastReceivedAddress)
	}
	return message + fmt.Sprintf(" 最後に受信したAvatar Parameterは %s で、AvatarBeaconのbasis parameterではありません。VRChat OSC経路自体は動いていますが、専用ギミックの座標parameterが止まっている可能性があります。", snapshot.LastReceivedAddress)
}

func avatarBeaconAutoFallbackAfter(cfg appcore.Config) time.Duration {
	cfg.Normalize()
	minutes := cfg.AutoCapture.Capture.AutoEnablePreplacedAfterMinutes
	if minutes <= 0 {
		minutes = appcore.DefaultConfig().AutoCapture.Capture.AutoEnablePreplacedAfterMinutes
	}
	return time.Duration(minutes) * time.Minute
}

func (l *Link) resetAvatarOSCSessionIfContextChangedLocked(cfg appcore.Config, now time.Time) {
	if !cfg.AutoCapture.Presence.WatchOutputLog {
		if l.avatarOSCContextAt.IsZero() {
			l.avatarOSCContextAt = now
		}
		return
	}
	meta := appcore.SnapshotVRChatWorld(cfg.AutoCapture.Presence.OutputLogDirectory)
	key := avatarOSCContextKey(meta)
	if key == "" {
		if l.avatarOSCContextAt.IsZero() {
			l.avatarOSCContextAt = now
		}
		return
	}
	if l.avatarOSCContextKey == "" {
		l.avatarOSCContextKey = key
		if l.avatarOSCContextAt.IsZero() {
			l.avatarOSCContextAt = now
		}
		return
	}
	if key == l.avatarOSCContextKey {
		return
	}
	l.avatarOSCContextKey = key
	l.avatarOSCContextAt = now
	l.avatarOSCBasisSamples = nil
	l.latestAvatarOSCBasis = avatarOSCBasisState{}
	l.avatarBeaconVersion = ""
	logWorldID, logInstanceID := worldMetadataLogFields(meta)
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(l.configPath), "avatar osc session reset: context_changed world_id=%q instance_id=%q avatar_id=%q", logWorldID, logInstanceID, meta.AvatarID)
}

func avatarOSCContextKey(meta appcore.AutoCaptureVRChatMetadata) string {
	parts := []string{}
	if meta.WorldID != "" || meta.InstanceID != "" {
		parts = append(parts, "world="+meta.WorldID, "instance="+meta.InstanceID)
	}
	if meta.AvatarID != "" {
		parts = append(parts, "avatar="+meta.AvatarID)
	}
	return strings.Join(parts, "|")
}

func (l *Link) rebuildAvatarOSCBasisLocked(cfg appcore.Config, now time.Time, logPath string) {
	previousStatus := l.latestAvatarOSCBasis.Status
	snapshot := l.latestAvatarOSCBasisSnapshotLocked(cfg, now)
	l.latestAvatarOSCBasis.Source = snapshot.Source
	l.latestAvatarOSCBasis.Status = snapshot.Status
	l.latestAvatarOSCBasis.UpdatedBy = snapshot.Source
	l.latestAvatarOSCBasis.LastError = snapshot.Error
	if snapshot.Status == "ready" {
		l.latestAvatarOSCBasis.Pose = snapshot.Pose
		if snapshot.UpdatedAt != "" {
			if parsed, parseErr := time.Parse(time.RFC3339Nano, snapshot.UpdatedAt); parseErr == nil {
				l.latestAvatarOSCBasis.UpdatedAt = parsed
				l.latestAvatarOSCBasis.ResolvedAt = parsed
			}
		} else {
			l.latestAvatarOSCBasis.UpdatedAt = now
			l.latestAvatarOSCBasis.ResolvedAt = now
		}
	}
	if snapshot.UpdatedAt != "" && snapshot.Status != "ready" {
		if parsed, parseErr := time.Parse(time.RFC3339Nano, snapshot.UpdatedAt); parseErr == nil {
			l.latestAvatarOSCBasis.UpdatedAt = parsed
			l.latestAvatarOSCBasis.ResolvedAt = parsed
		}
	}
	if snapshot.Status != "ready" {
		if previousStatus != snapshot.Status {
			appcore.AppendDiagnosticLog(logPath, "avatar osc basis resolve status: status=%q err=%q", snapshot.Status, snapshot.Error)
		}
		return
	}
	if previousStatus != snapshot.Status {
		appcore.AppendDiagnosticLog(logPath, "avatar osc basis resolved: source=%q updated_at=%q age_ms=%d pose=%+v", snapshot.Source, snapshot.UpdatedAt, snapshot.AgeMS, snapshot.Pose)
	}
}

func (l *Link) buildAvatarOSCBasisSampleLocked(cfg appcore.Config) (appcore.AvatarOSCBasisSample, string, bool, error) {
	cfg.AutoCapture.PlayerLocal.AvatarOSC.Normalize()
	if len(l.avatarOSCBasisSamples) == 0 {
		return appcore.AvatarOSCBasisSample{}, "", false, nil
	}
	scheme, positionRoot, forwardRoot, signSuffix := avatarOSCBasisAddressScheme(cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix)
	sample := appcore.AvatarOSCBasisSample{}
	signedSix := !l.avatarOSCBasisHasAnySignSampleLocked(positionRoot, forwardRoot, signSuffix)
	fillVector := l.fillAvatarOSCBasisVector
	if signedSix {
		scheme += "_main"
		fillVector = func(target *appcore.AvatarOSCBasisVectorSample, root string, signSuffix string) (bool, error) {
			return l.fillAvatarOSCBasisSignedVector(target, root, cfg.AutoCapture.PlayerLocal.AvatarOSC)
		}
	}
	ok, err := fillVector(&sample.Position, positionRoot, signSuffix)
	if err != nil || !ok {
		return appcore.AvatarOSCBasisSample{}, scheme, ok, err
	}
	ok, err = fillVector(&sample.Forward, forwardRoot, signSuffix)
	if err != nil || !ok {
		return appcore.AvatarOSCBasisSample{}, scheme, ok, err
	}
	if signedSix {
		sample.ReceivedAt = latestAvatarOSCSampleTime(l.avatarOSCBasisSamples, positionRoot, forwardRoot)
	} else {
		sample.ReceivedAt = latestAvatarOSCSampleTime(l.avatarOSCBasisSamples, positionRoot, forwardRoot, signSuffix)
	}
	return sample, scheme, true, nil
}

func (l *Link) storeAvatarOSCBasisSampleLocked(address string, sample avatarOSCBasisSample, affectsBasis bool, cfg appcore.Config) {
	if l.avatarOSCBasisSamples == nil {
		l.avatarOSCBasisSamples = make(map[string]avatarOSCBasisSample)
	}
	l.avatarOSCBasisSamples[address] = sample
	if len(l.avatarOSCBasisSamples) <= maxAvatarOSCSamples {
		return
	}
	var oldestAddress string
	var oldestTime time.Time
	for candidate, existing := range l.avatarOSCBasisSamples {
		if affectsBasis && avatarOSCBasisAddressAffectsBasis(candidate, cfg) {
			continue
		}
		if oldestAddress == "" || existing.ReceivedAt.Before(oldestTime) {
			oldestAddress = candidate
			oldestTime = existing.ReceivedAt
		}
	}
	if oldestAddress != "" {
		delete(l.avatarOSCBasisSamples, oldestAddress)
	}
}

func (l *Link) latestAvatarOSCBasisParameterSampleLocked(cfg appcore.Config) (string, time.Time) {
	var latestAddress string
	var latestTime time.Time
	for address, sample := range l.avatarOSCBasisSamples {
		if sample.ReceivedAt.IsZero() || !avatarOSCBasisAddressAffectsBasis(address, cfg) {
			continue
		}
		if latestTime.IsZero() || sample.ReceivedAt.After(latestTime) {
			latestTime = sample.ReceivedAt
			latestAddress = address
		}
	}
	return latestAddress, latestTime
}

func (l *Link) avatarOSCBasisHasAnySignSampleLocked(positionRoot string, forwardRoot string, signSuffix string) bool {
	for _, root := range []string{positionRoot, forwardRoot} {
		for _, axis := range []string{"x", "y", "z"} {
			if _, ok := l.lookupAvatarOSCBasisRawSample(root + "/" + axis + signSuffix); ok {
				return true
			}
		}
	}
	return false
}

func (l *Link) fillAvatarOSCBasisVector(target *appcore.AvatarOSCBasisVectorSample, root string, signSuffix string) (bool, error) {
	var any bool
	for _, axis := range []struct {
		name string
		set  func(appcore.AvatarOSCBasisAxisSample)
		get  func() *appcore.AvatarOSCBasisAxisSample
	}{
		{name: "x", get: func() *appcore.AvatarOSCBasisAxisSample { return &target.X }, set: func(sample appcore.AvatarOSCBasisAxisSample) { target.X = sample }},
		{name: "y", get: func() *appcore.AvatarOSCBasisAxisSample { return &target.Y }, set: func(sample appcore.AvatarOSCBasisAxisSample) { target.Y = sample }},
		{name: "z", get: func() *appcore.AvatarOSCBasisAxisSample { return &target.Z }, set: func(sample appcore.AvatarOSCBasisAxisSample) { target.Z = sample }},
	} {
		magnitudeSample, ok := l.lookupAvatarOSCBasisRawSample(root + "/" + axis.name)
		if !ok {
			return false, fmt.Errorf("partial avatar OSC basis sample: missing %s/%s", root, axis.name)
		}
		magnitude, ok := magnitudeSample.floatValue()
		if !ok {
			return false, fmt.Errorf("invalid avatar OSC basis sample: %s/%s", root, axis.name)
		}
		signSample, _ := l.lookupAvatarOSCBasisRawSample(root + "/" + axis.name + signSuffix)
		signFlag := 1.0
		if value, ok := signSample.floatValue(); ok {
			signFlag = value
		} else if value, ok := signSample.boolValue(); ok {
			if value {
				signFlag = 1
			} else {
				signFlag = 0
			}
		}
		axis.set(appcore.AvatarOSCBasisAxisSample{
			Magnitude: magnitude,
			SignFlag:  signFlag,
			Present:   true,
		})
		any = true
	}
	if !any {
		return false, fmt.Errorf("missing avatar OSC basis sample: %s", root)
	}
	return any, nil
}

func (l *Link) fillAvatarOSCBasisSignedVector(target *appcore.AvatarOSCBasisVectorSample, root string, cfg appcore.AutoCapturePlayerLocalAvatarOSCConfig) (bool, error) {
	var any bool
	for _, axis := range []struct {
		name string
		set  func(appcore.AvatarOSCBasisAxisSample)
	}{
		{name: "x", set: func(sample appcore.AvatarOSCBasisAxisSample) { target.X = sample }},
		{name: "y", set: func(sample appcore.AvatarOSCBasisAxisSample) { target.Y = sample }},
		{name: "z", set: func(sample appcore.AvatarOSCBasisAxisSample) { target.Z = sample }},
	} {
		rawSample, ok := l.lookupAvatarOSCBasisRawSample(root + "/" + axis.name)
		if !ok {
			return false, fmt.Errorf("partial avatar OSC basis sample: missing %s/%s", root, axis.name)
		}
		rawValue, ok := rawSample.floatValue()
		if !ok || math.IsNaN(rawValue) || math.IsInf(rawValue, 0) {
			return false, fmt.Errorf("invalid avatar OSC basis sample: %s/%s", root, axis.name)
		}
		signedValue := rawValue*2 - 1
		if signedValue > 1 {
			signedValue = 1
		}
		if signedValue < -1 {
			signedValue = -1
		}
		magnitude := math.Abs(signedValue)
		if cfg.InvertMagnitude {
			magnitude = 1 - magnitude
		}
		signFlag := 0.0
		if signedValue >= 0 {
			signFlag = 1
		}
		axis.set(appcore.AvatarOSCBasisAxisSample{
			Magnitude: magnitude,
			SignFlag:  signFlag,
			Present:   true,
		})
		any = true
	}
	if !any {
		return false, fmt.Errorf("missing avatar OSC basis sample: %s", root)
	}
	return any, nil
}

func (l *Link) lookupAvatarOSCBasisRawSample(address string) (avatarOSCBasisSample, bool) {
	canonicalAddress := canonicalAvatarOSCBasisAddress(address)
	if canonicalAddress == "" {
		return avatarOSCBasisSample{}, false
	}
	if sample, ok := l.avatarOSCBasisSamples[canonicalAddress]; ok {
		return sample, true
	}
	if sample, ok := l.avatarOSCBasisSamples["/avatar/parameters/"+canonicalAddress]; ok {
		return sample, true
	}
	return avatarOSCBasisSample{}, false
}

func (l *Link) formatAvatarOSCBasisValuesLocked(cfg appcore.Config) string {
	cfg.AutoCapture.PlayerLocal.AvatarOSC.Normalize()
	_, positionRoot, forwardRoot, signSuffix := avatarOSCBasisAddressScheme(cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix)
	includeSigns := l.avatarOSCBasisHasAnySignSampleLocked(positionRoot, forwardRoot, signSuffix)
	keys := avatarOSCBasisAddressKeys(cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix, includeSigns)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		sample, ok := l.lookupAvatarOSCBasisRawSample(key)
		if !ok {
			parts = append(parts, key+"=<missing>")
			continue
		}
		parts = append(parts, key+"="+formatAvatarOSCBasisSampleValue(sample))
	}
	return strings.Join(parts, " ")
}

func (l *Link) appendAvatarOSCSummaryLocked(cfg appcore.Config, logPath string, now time.Time) {
	snapshot := l.latestAvatarOSCBasisSnapshotLocked(cfg, now)
	appcore.AppendDiagnosticLog(
		logPath,
		"auto-capture avatar osc summary: status=%q raw=%d last=%q last_at=%q prefix=%q position=(x=%.3f y=%.3f z=%.3f) yaw=%.3f age_ms=%d err=%q values=%q",
		snapshot.Status,
		snapshot.RawSampleCount,
		snapshot.LastReceivedAddress,
		snapshot.LastReceivedAt,
		snapshot.ParameterPrefix,
		snapshot.Pose.Position.X,
		snapshot.Pose.Position.Y,
		snapshot.Pose.Position.Z,
		snapshot.Pose.Rotation.Y,
		snapshot.AgeMS,
		snapshot.Error,
		l.formatAvatarOSCBasisValuesLocked(cfg),
	)
}

func (l *Link) logAvatarBeaconVersionOSC(logPath string, address string, typeTags string, payload []byte) {
	if !strings.EqualFold(address, "/avatar/parameters/AvatarBeacon/version") {
		return
	}
	version, ok := decodeOSCFirstString(typeTags, payload)
	if !ok {
		appcore.AppendDiagnosticLog(logPath, "avatarbeacon version osc received invalid: address=%q types=%q values=%s", address, typeTags, formatOSCLogValues(typeTags, payload))
		return
	}
	l.mu.Lock()
	if l.avatarBeaconVersion == version {
		l.mu.Unlock()
		return
	}
	l.avatarBeaconVersion = version
	l.mu.Unlock()
	appcore.AppendDiagnosticLog(logPath, "avatarbeacon version osc received: address=%q version=%q", address, version)
}
