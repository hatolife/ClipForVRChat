package vrclink

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

const (
	// SendLogFileName は送信の記録を保存するファイル名。
	SendLogFileName = "osc_send.jsonl"
	// ReceiveLogFileName は受信と転送の記録を保存するファイル名。
	ReceiveLogFileName = "osc_recieve.jsonl"

	maxLogEntries      = 1000
	logPersistInterval = time.Second
	logNotifyInterval  = 250 * time.Millisecond
)

// LogEntry はOSCの1件のやりとりを表す。
type LogEntry struct {
	Seq       uint64 `json:"seq"`
	Time      string `json:"time"`
	Direction string `json:"direction"`
	Address   string `json:"address,omitempty"`
	TypeTags  string `json:"typeTags,omitempty"`
	Values    string `json:"values,omitempty"`
	Remote    string `json:"remote,omitempty"`
	Target    string `json:"target,omitempty"`
	Status    string `json:"status,omitempty"`
	Error     string `json:"error,omitempty"`
}

// logStream は送信か受信のどちらか一方の記録を持つ。
type logStream struct {
	kind       string
	fileName   string
	entries    []LogEntry
	seq        uint64
	dirty      bool
	lastWrite  time.Time
	lastNotify time.Time
}

// messageLog は送受信の記録を件数の上限付きで保持し、ファイルと呼び出し元へ伝える。
type messageLog struct {
	configPath string
	onChange   func(send bool, entries []LogEntry)

	mu             sync.Mutex
	send           logStream
	receive        logStream
	lastReceivedAt time.Time
}

func newMessageLog(configPath string, onChange func(send bool, entries []LogEntry)) *messageLog {
	return &messageLog{
		configPath: configPath,
		onChange:   onChange,
		send:       logStream{kind: "send", fileName: SendLogFileName},
		receive:    logStream{kind: "receive", fileName: ReceiveLogFileName},
	}
}

func (m *messageLog) stream(send bool) *logStream {
	if send {
		return &m.send
	}
	return &m.receive
}

func (m *messageLog) entries(send bool) []LogEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]LogEntry(nil), m.stream(send).entries...)
}

func (m *messageLog) lastReceived() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastReceivedAt
}

func (m *messageLog) lastSendSeq() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.send.seq
}

func (m *messageLog) record(entry LogEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recordLocked(entry)
}

func (m *messageLog) recordLocked(entry LogEntry) {
	now := time.Now()
	if entry.Direction == "receive" && entry.Status != "invalid" {
		m.lastReceivedAt = now
	}
	send := entry.Direction == "send"
	stream := m.stream(send)
	stream.seq++
	entry.Seq = stream.seq
	if strings.TrimSpace(entry.Time) == "" {
		entry.Time = now.Format("15:04:05.000")
	}
	if strings.TrimSpace(entry.Status) == "" {
		entry.Status = "ok"
	}
	stream.entries = append(stream.entries, entry)
	if len(stream.entries) > maxLogEntries {
		stream.entries = append([]LogEntry(nil), stream.entries[len(stream.entries)-maxLogEntries:]...)
	}
	stream.dirty = true
	m.writeLocked(stream, false)
	if m.onChange == nil || (!stream.lastNotify.IsZero() && now.Sub(stream.lastNotify) < logNotifyInterval) {
		return
	}
	stream.lastNotify = now
	m.onChange(send, append([]LogEntry(nil), stream.entries...))
}

// recordDebugResult は手動送信の結果を残す。送信処理の記録で既に残っている場合は重ねない。
func (m *messageLog) recordDebugResult(beforeSeq uint64, result appcore.DebugOSCSendResult, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.send.entries) - 1; i >= 0; i-- {
		entry := m.send.entries[i]
		if entry.Seq <= beforeSeq {
			break
		}
		if entry.Address == result.Address && entry.Target == result.Target {
			return
		}
	}
	entry := LogEntry{Direction: "send", Address: result.Address, TypeTags: result.TypeTags, Target: result.Target, Status: "ok"}
	if err != nil {
		entry.Status = "error"
		entry.Error = err.Error()
	}
	m.recordLocked(entry)
}

func (m *messageLog) flush() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.writeLocked(&m.receive, true)
	m.writeLocked(&m.send, true)
}

func (m *messageLog) writeLocked(stream *logStream, force bool) {
	if !stream.dirty && !(force && len(stream.entries) > 0) {
		return
	}
	now := time.Now()
	if !force && !stream.lastWrite.IsZero() && now.Sub(stream.lastWrite) < logPersistInterval {
		return
	}
	stream.lastWrite = now
	path := filepath.Join(appcore.DiagnosticLogDir(m.configPath), stream.fileName)
	if err := writeLogFile(path, stream.entries); err != nil {
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(m.configPath), "osc %s log write error: path=%q err=%v", stream.kind, path, err)
		return
	}
	stream.dirty = false
}

func writeLogFile(path string, entries []LogEntry) error {
	var builder strings.Builder
	for _, entry := range entries {
		data, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		builder.Write(data)
		builder.WriteByte('\n')
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return appcore.WritePrivateFile(path, []byte(builder.String()))
}
