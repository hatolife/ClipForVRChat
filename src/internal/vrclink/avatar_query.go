package vrclink

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

// VRChat can suppress unchanged parameters. On a cold start it may send
// unrelated OSC events for minutes without ever sending all six axes.
func (l *Link) seedAvatarOnStartup(ctx context.Context, seq uint64) {
	for _, delay := range []time.Duration{500 * time.Millisecond, 2 * time.Second, 5 * time.Second} {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if !l.tryAvatarQuery(ctx, seq) {
			return
		}
	}
}

// RecheckAvatarBeacon is for an explicit connection check, not the UI poll.
// A stopped or silent receiver cannot identify an active local OSC session.
func (l *Link) RecheckAvatarBeacon(ctx context.Context) {
	l.mu.Lock()
	seq, listening := l.receiverSeq, l.cancel != nil
	l.mu.Unlock()
	if !listening || ctx == nil {
		return
	}
	if age := time.Since(l.LastReceivedAt()); age < 0 || age >= ConnectionFreshness {
		return
	}
	l.tryAvatarQuery(ctx, seq)
}

type avatarQueryTarget struct {
	name    string
	port    int
	oscPort int
	session avatarBasisContext
	since   time.Time
}

func (l *Link) queryTargetLocked(cfg appcore.Config, seq uint64) (avatarQueryTarget, bool) {
	ac := cfg.AutoCapture
	scheme, position, forward, sign := avatarOSCBasisAddressScheme(ac.PlayerLocal.AvatarOSC.ParameterPrefix)
	if l.receiverSeq != seq || !ac.Presence.WatchOutputLog || ac.PlayerLocal.BasisSource != appcore.PlayerLocalBasisSourceAvatarOSC ||
		(ac.OSC.Host != "127.0.0.1" && ac.OSC.Host != "localhost") || scheme != "AvatarBeacon" {
		return avatarQueryTarget{}, false
	}
	l.resetAvatarOSCSessionIfContextChangedLocked(cfg, time.Now())
	if !l.latestAvatarOSCBasis.UpdatedAt.IsZero() || l.avatarOSCBasisHasAnySignSampleLocked(position, forward, sign) {
		return avatarQueryTarget{}, false
	}
	name, port := l.avatarWorldLog.LocalOSCQuery()
	return avatarQueryTarget{
		name: name, port: port, oscPort: ac.OSC.SendPort,
		session: l.avatarOSCContext, since: l.avatarOSCContextAt,
	}, true
}

// Return true only if the receiver can still benefit from a later try.
func (l *Link) tryAvatarQuery(ctx context.Context, seq uint64) bool {
	cfg := l.config()
	cfg.AutoCapture.PlayerLocal.Normalize()
	l.mu.Lock()
	target, eligible := l.queryTargetLocked(cfg, seq)
	l.mu.Unlock()
	if !eligible || ctx.Err() != nil {
		return false
	}
	if target.port == 0 || target.session.worldID == "" {
		return true
	}

	started := time.Now()
	samples := target.read(ctx, started)
	if samples == nil {
		return true
	}
	// Validate a complete snapshot in isolation before touching the live
	// receiver. No incomplete (or all-zero) response may seed later updates.
	candidate := Link{avatarOSCBasisSamples: samples}
	if !candidate.avatarBasisFromSamplesLocked(cfg, started).Fresh {
		return true
	}

	cfg = l.config()
	cfg.AutoCapture.PlayerLocal.Normalize()
	l.mu.Lock()
	defer l.mu.Unlock()
	current, eligible := l.queryTargetLocked(cfg, seq)
	if !eligible || ctx.Err() != nil {
		return false
	}
	if current != target {
		return true
	}
	if _, at := l.latestAvatarOSCBasisParameterSampleLocked(cfg); !at.Before(started) {
		return true
	}
	for key, sample := range samples {
		l.storeAvatarOSCBasisSampleLocked(key, sample, cfg)
	}
	logPath := appcore.DiagnosticLogPath(l.configPath)
	l.rebuildAvatarOSCBasisLocked(cfg, time.Now(), logPath)
	appcore.AppendDiagnosticLog(logPath, "avatar osc basis acquired: source=OSCQuery axes=6")
	return false
}

type avatarQueryNode struct {
	FullPath string `json:"FULL_PATH"`
	Type     string
	Access   int
	Value    []*float32
	Contents map[string]avatarQueryNode
}

func (t avatarQueryTarget) read(parent context.Context, at time.Time) map[string]avatarOSCBasisSample {
	ctx, cancel := context.WithTimeout(parent, 1200*time.Millisecond)
	defer cancel()
	// No proxy, redirects, user-provided URLs or remote hosts.
	transport := &http.Transport{DisableCompression: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string, out any) bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(t.port)+path, nil)
		if err != nil {
			return false
		}
		res, err := client.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return false
		}
		const limit = 64 << 10
		data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		return err == nil && len(data) <= limit && json.Unmarshal(data, out) == nil
	}
	var info struct {
		Name      string
		IP        string `json:"OSC_IP"`
		Port      int    `json:"OSC_PORT"`
		Transport string `json:"OSC_TRANSPORT"`
	}
	if !get("/?HOST_INFO", &info) || info.Name != t.name || info.IP != "127.0.0.1" || info.Port != t.oscPort || info.Transport != "UDP" {
		return nil
	}
	const base = "/avatar/parameters/avatar_beacon"
	var tree avatarQueryNode
	if !get(base, &tree) || tree.FullPath != base {
		return nil
	}
	samples := make(map[string]avatarOSCBasisSample, 6)
	for _, part := range []string{"coord", "forward"} {
		group := tree.Contents[part]
		for _, axis := range []string{"x", "y", "z"} {
			leaf := group.Contents[axis]
			if _, legacy := group.Contents[axis+"Sign"]; legacy || leaf.FullPath != base+"/"+part+"/"+axis || leaf.Type != "f" || leaf.Access&1 == 0 ||
				len(leaf.Value) != 1 || leaf.Value[0] == nil || *leaf.Value[0] < 0 || *leaf.Value[0] > 1 {
				return nil
			}
			samples["avatar_beacon/"+part+"/"+axis] = avatarOSCBasisSample{HasFloat: true, Float: float64(*leaf.Value[0]), ReceivedAt: at}
		}
	}
	return samples
}
