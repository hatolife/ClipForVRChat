package vrclink

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

const summaryLogInterval = 10 * time.Second

// Restart は設定に合わせて受信を始める。宛先が変わらなければ、動いている受信を続ける。
func (l *Link) Restart(parent context.Context, cfg appcore.Config) {
	cfg.Normalize()
	logPath := appcore.DiagnosticLogPath(l.configPath)
	host, port := receiverEndpoint(cfg)
	forwardKey := oscForwardConfigKey(cfg.AutoCapture.OSC.Forward)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil && l.receiverHost == host && l.receiverPort == port && l.receiverLogPath == logPath && l.receiverForwardKey == forwardKey {
		appcore.AppendDiagnosticLog(logPath, "auto-capture osc receiver keep: addr=%s:%d basis_source=%q", host, port, cfg.AutoCapture.PlayerLocal.BasisSource)
		return
	}
	l.stopLocked()
	if parent == nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	l.cancel = cancel
	l.receiverHost = host
	l.receiverPort = port
	l.receiverLogPath = logPath
	l.receiverForwardKey = forwardKey
	l.receiverSeq++
	l.receiverDone = make(chan struct{})
	go l.runReceiver(ctx, l.receiverSeq, host, port, cfg.AutoCapture, logPath, l.receiverDone)
}

// Stop は受信を止める。
func (l *Link) Stop() {
	l.mu.Lock()
	l.stopLocked()
	l.mu.Unlock()
	l.flushAvatarCache()
}

func (l *Link) stopLocked() {
	if l.cancel == nil {
		return
	}
	l.cancel()
	l.clearReceiverLocked()
}

func (l *Link) clearReceiverLocked() {
	l.cancel = nil
	l.receiverHost = ""
	l.receiverPort = 0
	l.receiverLogPath = ""
	l.receiverForwardKey = ""
	l.receiverDone = nil
	l.receiverSeq++
}

func (l *Link) finishReceiver(seq uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.receiverSeq == seq {
		l.clearReceiverLocked()
	}
}

func oscForwardConfigKey(cfg appcore.OSCForwardConfig) string {
	cfg.Normalize()
	data, err := json.Marshal(cfg)
	if err != nil {
		return ""
	}
	return string(data)
}

func receiverEndpoint(cfg appcore.Config) (string, int) {
	host := strings.TrimSpace(cfg.AutoCapture.OSC.Host)
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.AutoCapture.OSC.ReceivePort
	if port <= 0 || port > 65535 {
		port = 9001
	}
	return host, port
}

func (l *Link) runReceiver(ctx context.Context, seq uint64, host string, port int, cfg appcore.AutoCaptureConfig, logPath string, done chan struct{}) {
	defer close(done)
	defer l.finishReceiver(seq)
	addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf("%s:%d", host, port))
	if err != nil {
		appcore.AppendDiagnosticLog(logPath, "auto-capture osc receiver resolve error: %v", err)
		return
	}
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		appcore.AppendDiagnosticLog(logPath, "auto-capture osc receiver listen error: addr=%s err=%v", addr.String(), err)
		return
	}
	defer conn.Close()
	appcore.AppendDiagnosticLog(logPath, "auto-capture osc receiver start: addr=%s basis_source=%q", addr.String(), cfg.PlayerLocal.BasisSource)
	forwarder := newOSCForwarder(cfg.OSC, addr, logPath, l.log.record)
	defer forwarder.Close()
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		defer conn.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				l.flushAvatarCache()
			}
		}
	}()
	buf := make([]byte, 2048)
	summary := summaryLogTimes{}
	queryStarted := false
	for {
		n, remoteAddr, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				appcore.AppendDiagnosticLog(logPath, "auto-capture osc receiver stop: err=%v", ctx.Err())
				return
			}
			appcore.AppendDiagnosticLog(logPath, "auto-capture osc receiver read error: %v", err)
			continue
		}
		packet := append([]byte(nil), buf[:n]...)
		address, handled := l.handlePacket(packet, oscRemoteAddrString(remoteAddr), remoteAddr.IP.IsLoopback(), time.Now(), logPath, &summary)
		forwarder.Forward(packet, address, handled)
		if !queryStarted && remoteAddr.IP.IsLoopback() && strings.HasPrefix(address, "/avatar/parameters/") {
			queryStarted = true
			go l.seedAvatarOnStartup(ctx, seq)
		}
	}
}

// summaryLogTimes は同じ内容の診断ログを間引くための、次に書く時刻を持つ。
type summaryLogTimes struct {
	pose   time.Time
	avatar time.Time
}

// HandlePacket は1件のOSCを受信したものとして扱う。
func (l *Link) HandlePacket(packet []byte, receivedAt time.Time) {
	l.handlePacket(packet, "", false, receivedAt, appcore.DiagnosticLogPath(l.configPath), &summaryLogTimes{})
}

// handlePacket は受信したOSCを記録して値を取り込み、アドレスと、このアプリが使う値だったかを返す。
func (l *Link) handlePacket(packet []byte, remote string, loopback bool, now time.Time, logPath string, summary *summaryLogTimes) (string, bool) {
	address, typeTags, payload, ok := appcore.ParseOSCPacket(packet)
	if !ok {
		preview := hexPreview(packet, 96)
		appcore.AppendDiagnosticLog(logPath, "auto-capture osc received invalid: remote=%q bytes=%d hex_preview=%q", remote, len(packet), preview)
		l.log.record(LogEntry{Direction: "receive", Remote: remote, Status: "invalid", Error: "invalid OSC packet", Values: preview})
		return "", false
	}
	l.log.record(LogEntry{Direction: "receive", Address: address, TypeTags: typeTags, Values: formatOSCLogValues(typeTags, payload), Remote: remote, Status: "ok"})
	handled := loopback && l.handleDolly(address, typeTags, payload, now)
	if sample, ok := appcore.DecodeOSCUserCameraSample(address, typeTags, payload); ok {
		handled = true
		l.storeUserCameraSample(sample, now, logPath, summary)
	}
	if strings.HasPrefix(address, "/avatar/parameters/") {
		handled = true
		l.logAvatarBeaconVersionOSC(logPath, address, typeTags, payload)
		l.storeAvatarParameter(address, typeTags, payload, now, logPath, summary)
	}
	return address, handled
}

func (l *Link) storeUserCameraSample(sample appcore.UserCameraOSCSample, now time.Time, logPath string, summary *summaryLogTimes) {
	l.mu.Lock()
	if l.userCameraSamples == nil {
		l.userCameraSamples = make(map[string]CameraSample)
	}
	l.cameraSequence++
	l.userCameraSamples[sample.Address] = CameraSample{UserCameraOSCSample: sample, ReceivedAt: now, Sequence: l.cameraSequence}
	if sample.HasPose {
		l.latestPose = sample.Pose
		l.poseAt = now
	}
	l.mu.Unlock()
	if sample.HasPose && !now.Before(summary.pose) {
		pose := sample.Pose
		appcore.AppendDiagnosticLog(logPath, "auto-capture pose received: x=%.3f y=%.3f z=%.3f rx=%.3f ry=%.3f rz=%.3f", pose.Position.X, pose.Position.Y, pose.Position.Z, pose.Rotation.X, pose.Rotation.Y, pose.Rotation.Z)
		summary.pose = now.Add(summaryLogInterval)
	}
}

func (l *Link) storeAvatarParameter(address string, typeTags string, payload []byte, now time.Time, logPath string, summary *summaryLogTimes) {
	sample, ok := decodeAvatarOSCBasisSample(typeTags, payload)
	if !ok {
		return
	}
	sample.ReceivedAt = now
	canonicalAddress := canonicalAvatarOSCBasisAddress(address)
	if canonicalAddress == "" {
		return
	}
	cfg := l.config()
	l.mu.Lock()
	defer l.mu.Unlock()
	affectsBasis := avatarOSCBasisAddressAffectsBasis(canonicalAddress, cfg)
	// 変更後の1件目を消さないよう、受信値を入れる前に以前の軸を破棄する。
	if affectsBasis {
		cfg.Normalize()
		l.resetAvatarOSCSessionIfContextChangedLocked(cfg, now)
	}
	l.storeAvatarOSCBasisSampleLocked(canonicalAddress, sample, cfg)
	if affectsBasis {
		l.rebuildAvatarOSCBasisLocked(cfg, now, logPath)
	}
	if !now.Before(summary.avatar) {
		l.appendAvatarOSCSummaryLocked(cfg, logPath, now)
		summary.avatar = now.Add(summaryLogInterval)
	}
}

func oscRemoteAddrString(addr *net.UDPAddr) string {
	if addr == nil {
		return ""
	}
	return addr.String()
}
