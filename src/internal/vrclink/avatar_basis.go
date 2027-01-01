package vrclink

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

type avatarOSCBasisState struct {
	Status    string
	Pose      appcore.CameraPoseConfig
	UpdatedAt time.Time
	Restored  bool // 起動時の記録を受信中の信号として扱わない。
}

type avatarBasisContext struct {
	worldID, instanceID, avatarID string
	decoder                       appcore.AutoCapturePlayerLocalAvatarOSCConfig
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
	return l.latestAvatarOSCBasisSnapshotLocked(cfg, now)
}

// usable は現在値と、同じワールドで最後に正常に復元した値を撮影に使えるか返す。
// Fresh は実際に受信した時刻から判定し、保持した値を受信中とはしない。
func (s PlayerBasisSnapshot) usable() bool {
	return (s.Status == "ready" && s.Fresh) || (s.Source == "avatar_osc" && s.Status == "last_known" && s.UpdatedAt != "")
}

func (s PlayerBasisSnapshot) capturePose() (appcore.CameraPoseConfig, error) {
	if s.usable() {
		return s.Pose, nil
	}
	if s.Source == "manual" {
		return appcore.CameraPoseConfig{}, fmt.Errorf("プレイヤー基準位置が未設定のため、player_local構図を撮影できません。いまのカメラ位置をプレイヤー基準として保存してください")
	}
	if s.Error != "" {
		return appcore.CameraPoseConfig{}, fmt.Errorf("%s", s.Error)
	}
	return appcore.CameraPoseConfig{}, fmt.Errorf("AvatarBeaconの位置をまだ受信していません。VRChatのOSC送信とアバターを確認してください")
}

func (l *Link) latestAvatarOSCBasisSnapshotLocked(cfg appcore.Config, now time.Time) PlayerBasisSnapshot {
	cfg.Normalize()
	l.resetAvatarOSCSessionIfContextChangedLocked(cfg, now)
	return l.avatarBasisFromSamplesLocked(cfg, now)
}

func (l *Link) avatarBasisFromSamplesLocked(cfg appcore.Config, now time.Time) PlayerBasisSnapshot {
	lastAddress, lastReceivedAt := latestAvatarOSCParameterSample(l.avatarOSCBasisSamples)
	snapshot := PlayerBasisSnapshot{
		Source:              appcore.PlayerLocalBasisSourceAvatarOSC,
		Configured:          true,
		Status:              "missing",
		ParameterPrefix:     canonicalAvatarOSCBasisAddress(cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix),
		RawSampleCount:      len(l.avatarOSCBasisSamples),
		LastReceivedAddress: lastAddress,
	}
	if !lastReceivedAt.IsZero() {
		snapshot.LastReceivedAt = lastReceivedAt.Format(time.RFC3339Nano)
	}
	sample, scheme, ok, err := l.buildAvatarOSCBasisSampleLocked(cfg)
	last := &l.latestAvatarOSCBasis
	if ok {
		// 受信時点で値全体を検証する。画面の参照、別パラメーターの受信、
		// エラーでは正常値の時刻を更新しない。
		at := sample.ReceivedAt
		if at.After(now) {
			at = now
		}
		decoder := cfg.AutoCapture.PlayerLocal.AvatarOSC
		var pose appcore.CameraPoseConfig
		pose, err = appcore.RestoreAvatarOSCBasisPose(sample, decoder, at)
		if err == nil && strings.HasSuffix(scheme, "_main") && !avatarPositionWithinRange(pose.Position, decoder.PositionScale) {
			err = fmt.Errorf("AvatarBeaconの座標が送信範囲の端にあります。ワールドの読み込み後にもう一度お試しください")
		}
		if err == nil && !sample.ReceivedAt.Before(last.UpdatedAt) {
			newValue := sample.ReceivedAt.After(last.UpdatedAt) || last.Pose != pose || last.Restored
			if newValue && l.avatarCache.worldKnown && cfg.AutoCapture.PlayerLocal.BasisSource == appcore.PlayerLocalBasisSourceAvatarOSC {
				l.avatarCache.pending = avatarBasisSave{context: l.avatarOSCContext, pose: pose, at: sample.ReceivedAt}
			}
			last.Pose, last.UpdatedAt, last.Restored = pose, sample.ReceivedAt, false
		}
	}
	if !last.UpdatedAt.IsZero() {
		age := now.Sub(last.UpdatedAt)
		snapshot.Pose = last.Pose
		snapshot.UpdatedAt = last.UpdatedAt.Format(time.RFC3339Nano)
		snapshot.AgeMS = age.Milliseconds()
		snapshot.Status = "last_known"
		if ok && err == nil && sample.ReceivedAt.Equal(last.UpdatedAt) && age <= time.Duration(cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec)*time.Second {
			snapshot.Status = "ready"
			snapshot.Fresh = true
		}
		return snapshot
	}
	if _, at := l.latestAvatarOSCBasisParameterSampleLocked(cfg); at.IsZero() {
		snapshot.AgeMS = now.Sub(l.avatarOSCContextAt).Milliseconds()
		snapshot.AutoFallback = now.Sub(l.avatarOSCContextAt) >= avatarBeaconAutoFallbackAfter(cfg)
	}
	if err != nil {
		msg := strings.ToLower(err.Error())
		switch {
		case strings.Contains(msg, "partial"):
			snapshot.Status = "partial"
		case strings.Contains(msg, "missing"):
			snapshot.Status = "missing"
		default:
			snapshot.Status = "invalid"
			snapshot.Error = err.Error()
			return snapshot
		}
	}
	// A manual basis never initiates a query. Keep the parameter names for
	// users inspecting the separate AvatarBeacon diagnostic in this mode.
	switch {
	case normalizePlayerLocalBasisSource(cfg.AutoCapture.PlayerLocal.BasisSource) == "manual":
		snapshot.Error = "AvatarBeaconの位置と向きがまだそろっていません。VRChatのOSCを有効にし、avatar OSC parameter の avatar_beacon/coord/* / avatar_beacon/forward/* を確認してください。"
	case snapshot.Status == "partial":
		snapshot.Error = "AvatarBeaconの位置と向きがまだそろっていません。少し動くか、接続画面で「もう一度確認する」を押してください。"
	default:
		snapshot.Error = "AvatarBeaconの位置が届いていません。VRChatでOSCをオンにして、接続画面で「もう一度確認する」を押してください。"
	}
	return snapshot
}

func avatarBeaconAutoFallbackAfter(cfg appcore.Config) time.Duration {
	cfg.Normalize()
	minutes := cfg.AutoCapture.Capture.AutoEnablePreplacedAfterMinutes
	if minutes <= 0 {
		minutes = appcore.DefaultConfig().AutoCapture.Capture.AutoEnablePreplacedAfterMinutes
	}
	return time.Duration(minutes) * time.Minute
}

// ワールドをまたいでワールド座標を流用しない。アバターだけが替わった場合は
// 軸ごとの未完成データだけを捨て、次の座標がそろうまでは直前の位置と向きを使う。
func (l *Link) resetAvatarOSCSessionIfContextChangedLocked(cfg appcore.Config, now time.Time) {
	if l.avatarOSCContextAt.IsZero() {
		l.avatarOSCContextAt = now
	}
	decoder := cfg.AutoCapture.PlayerLocal.AvatarOSC
	decoder.FreshnessSec = 0 // 受信中か判定する秒数の変更では座標の意味は変わらない。
	prev := &l.avatarOSCContext
	changed := prev.decoder.ParameterPrefix != "" && prev.decoder != decoder
	prev.decoder = decoder
	var avatarChanged bool
	instanceWasMissing := prev.instanceID == ""
	l.avatarCache.worldKnown = false
	if cfg.AutoCapture.Presence.WatchOutputLog {
		meta := l.avatarWorldLog.Snapshot(cfg.AutoCapture.Presence.OutputLogDirectory)
		if meta.WorldID != "" {
			l.avatarCache.worldKnown = true
			if prev.worldID != "" && (meta.WorldID != prev.worldID || (meta.InstanceID != "" && prev.instanceID != "" && meta.InstanceID != prev.instanceID)) {
				changed = true
				prev.instanceID = ""
			}
			prev.worldID = meta.WorldID
			if meta.InstanceID != "" {
				prev.instanceID = meta.InstanceID
			}
		}
		if meta.AvatarID != "" {
			avatarChanged = prev.avatarID != "" && prev.avatarID != meta.AvatarID
			prev.avatarID = meta.AvatarID
		}
	}
	l.restoreAvatarCacheLocked(now, changed, instanceWasMissing && prev.instanceID != "")
	if !changed && !avatarChanged {
		return
	}
	l.avatarOSCContextAt = now
	l.avatarOSCBasisSamples = nil
	if changed {
		l.latestAvatarOSCBasis = avatarOSCBasisState{}
	}
	l.avatarBeaconVersion = ""
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(l.configPath), "avatar osc session reset: context_changed avatar_changed=%t retained_pose=%t", avatarChanged, !l.latestAvatarOSCBasis.UpdatedAt.IsZero())
}

func (l *Link) rebuildAvatarOSCBasisLocked(cfg appcore.Config, now time.Time, logPath string) {
	previousStatus := l.latestAvatarOSCBasis.Status
	snapshot := l.avatarBasisFromSamplesLocked(cfg, now)
	l.latestAvatarOSCBasis.Status = snapshot.Status
	if previousStatus == snapshot.Status {
		return
	}
	if !snapshot.usable() {
		appcore.AppendDiagnosticLog(logPath, "avatar osc basis resolve status: status=%q err=%q", snapshot.Status, snapshot.Error)
		return
	}
	appcore.AppendDiagnosticLog(logPath, "avatar osc basis resolved: source=%q status=%q updated_at=%q age_ms=%d", snapshot.Source, snapshot.Status, snapshot.UpdatedAt, snapshot.AgeMS)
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
	_, sample.ReceivedAt = l.latestAvatarOSCBasisParameterSampleLocked(cfg)
	return sample, scheme, true, nil
}

func (l *Link) storeAvatarOSCBasisSampleLocked(address string, sample avatarOSCBasisSample, cfg appcore.Config) {
	if l.avatarOSCBasisSamples == nil {
		l.avatarOSCBasisSamples = make(map[string]avatarOSCBasisSample)
	}
	if older, ok := l.avatarOSCBasisSamples[address]; ok && sample.ReceivedAt.Before(older.ReceivedAt) {
		return
	}
	l.avatarOSCBasisSamples[address] = sample
	if len(l.avatarOSCBasisSamples) <= maxAvatarOSCSamples {
		return
	}
	var oldestAddress string
	var oldestTime time.Time
	for candidate, existing := range l.avatarOSCBasisSamples {
		if avatarOSCBasisAddressAffectsBasis(candidate, cfg) {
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
	var address string
	var latest time.Time
	for _, key := range avatarOSCBasisAddressKeys(cfg.AutoCapture.PlayerLocal.AvatarOSC.ParameterPrefix, true) {
		if sample, ok := l.lookupAvatarOSCBasisRawSample(key); ok && sample.ReceivedAt.After(latest) {
			address = key
			latest = sample.ReceivedAt
		}
	}
	return address, latest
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
