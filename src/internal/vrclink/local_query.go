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

type localQuery struct {
	transport *http.Transport
	get       func(string, any) bool
}

func (t avatarQueryTarget) localQuery(ctx context.Context) (localQuery, bool) {
	if t.port < 1024 || t.port > 65535 {
		return localQuery{}, false
	}
	// No proxy, redirects, user-provided URLs or remote hosts.
	transport := &http.Transport{DisableCompression: true}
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
	if !get("/?HOST_INFO", &info) || t.name == "" || t.oscPort < 1 || t.oscPort > 65535 ||
		info.Name != t.name || info.IP != "127.0.0.1" || info.Port != t.oscPort || info.Transport != "UDP" {
		transport.CloseIdleConnections()
		return localQuery{}, false
	}

	return localQuery{transport, get}, true
}

// Check the current local client without stopping a playing path.
// Missing and malformed states never authorize an import.
func (l *Link) StreamDollyIdle(parent context.Context, cfg appcore.Config) bool {
	ac := cfg.AutoCapture
	if parent.Err() != nil || !ac.Presence.WatchOutputLog || (ac.OSC.Host != "127.0.0.1" && ac.OSC.Host != "localhost") {
		return false
	}
	current := func() avatarQueryTarget {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.cancel == nil {
			return avatarQueryTarget{}
		}
		l.resetAvatarOSCSessionIfContextChangedLocked(cfg, time.Now())
		name, port := l.avatarWorldLog.LocalOSCQuery()
		return avatarQueryTarget{name: name, port: port, oscPort: ac.OSC.SendPort, session: l.avatarOSCContext, since: l.avatarOSCContextAt}
	}
	t := current()
	return t.session.worldID != "" && t.streamDollyIdle(parent) && current() == t
}

func (t avatarQueryTarget) streamDollyIdle(parent context.Context) bool {
	ctx, cancel := context.WithTimeout(parent, 800*time.Millisecond)
	defer cancel()
	q, ok := t.localQuery(ctx)
	if !ok {
		return false
	}
	defer q.transport.CloseIdleConnections()
	check := func(path string, want bool) bool {
		var leaf struct {
			FullPath string `json:"FULL_PATH"`
			Type     string
			Access   int
			Value    []*bool
		}
		return q.get(path, &leaf) && leaf.FullPath == path && leaf.Access&1 != 0 && (leaf.Type == "T" || leaf.Type == "F") &&
			len(leaf.Value) == 1 && leaf.Value[0] != nil && *leaf.Value[0] == want
	}
	return check("/usercamera/Streaming", true) && check("/usercamera/DollyPathsStayVisible", false) && check("/dolly/Play", false)
}
