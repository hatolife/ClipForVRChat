package vrclink

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

// 保存するのは直近の正常な1件だけ。アバター名、ワールドID、招待情報を
// 含み得るインスタンスID、受信したパラメーターの一覧は書き出さない。
type avatarBasisFile struct {
	Key       string                   `json:"key"`
	Instance  string                   `json:"instance,omitempty"`
	Pose      appcore.CameraPoseConfig `json:"pose"`
	UpdatedAt time.Time                `json:"updatedAt"`
}

type avatarBasisSave struct {
	context avatarBasisContext
	pose    appcore.CameraPoseConfig
	at      time.Time
}

type avatarBasisCache struct {
	path       string
	startup    *avatarBasisFile
	worldKnown bool
	pending    avatarBasisSave // Link.mu
	writeMu    sync.Mutex      // ディスクへの書き込み中は受信を止めない。
	written    avatarBasisSave
	failed     bool
}

func (l *Link) loadAvatarCache() {
	if l.configPath == "" {
		return
	}
	c := &l.avatarCache
	c.path = filepath.Join(filepath.Dir(l.configPath), "avatar-beacon-last.json")
	f, err := os.Open(c.path) // #nosec G304 -- fixed filename beside the app config.
	if err != nil {
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4096))
	var saved avatarBasisFile
	if err == nil && len(data) < 4096 && json.Unmarshal(data, &saved) == nil {
		c.startup = &saved
	}
}

func avatarInstanceKey(id string) string {
	if id == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
}

// 位置や時刻が欠けた記録も検出できるよう、照合には値全体を含める。
// 復元の可否は経過時間やアバターの変更に依存しない。
func (s avatarBasisFile) keyFor(ctx avatarBasisContext) string {
	data, err := json.Marshal([]any{1, ctx.worldID, ctx.decoder, s.Instance, s.Pose, s.UpdatedAt})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (s avatarBasisFile) matches(ctx avatarBasisContext, now time.Time) bool {
	if ctx.worldID == "" || s.Key == "" || s.UpdatedAt.IsZero() || s.UpdatedAt.After(now) ||
		(s.Instance != "" && ctx.instanceID != "" && s.Instance != avatarInstanceKey(ctx.instanceID)) {
		return false
	}
	r, p := s.Pose.Rotation, s.Pose.Position
	return r.X == 0 && r.Z == 0 && math.Abs(r.Y) <= 180 &&
		max(math.Abs(p.X), math.Abs(p.Y), math.Abs(p.Z)) <= ctx.decoder.MaxAbsPosition &&
		s.Key == s.keyFor(ctx)
}

// 起動後初めて確認できたワールドでのみ照合する。途中の移動や
// 新しい正常な受信の後に、古いファイルで基準を上書きしない。
func (l *Link) restoreAvatarCacheLocked(now time.Time, changed, instanceKnown bool) {
	c, last := &l.avatarCache, &l.latestAvatarOSCBasis
	if changed || (!last.UpdatedAt.IsZero() && !last.Restored) {
		c.startup = nil
		return
	}
	if !c.worldKnown {
		if last.Restored {
			*last = avatarOSCBasisState{}
		}
		return
	}
	if c.startup == nil || (last.Restored && !instanceKnown) {
		return
	}
	if !c.startup.matches(l.avatarOSCContext, now) {
		c.startup = nil
		if last.Restored {
			*last = avatarOSCBasisState{}
		}
		return
	}
	if last.Restored {
		return
	}
	*last = avatarOSCBasisState{Status: "last_known", Pose: c.startup.Pose, UpdatedAt: c.startup.UpdatedAt, Restored: true}
	appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(l.configPath), "avatar osc basis restored: status=last_known age_ms=%d", now.Sub(last.UpdatedAt).Milliseconds())
}

func (l *Link) flushAvatarCache() {
	c := &l.avatarCache
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	l.mu.Lock()
	next := c.pending
	l.mu.Unlock()
	if c.path == "" || next.at.IsZero() || next == c.written {
		return
	}
	record := avatarBasisFile{Pose: next.pose, UpdatedAt: next.at, Instance: avatarInstanceKey(next.context.instanceID)}
	record.Key = record.keyFor(next.context)
	if err := record.write(c.path); err != nil {
		if !c.failed {
			appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(l.configPath), "avatar osc basis cache write failed")
		}
		c.failed = true
		return
	}
	c.failed = false
	c.written = next
}

func (s avatarBasisFile) write(path string) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".avatar-beacon-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
