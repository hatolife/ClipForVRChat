package vrclink

import (
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

type oscForwarder struct {
	mode    string
	targets []oscForwardTarget
	logPath string
	trace   func(LogEntry)

	forwarded uint64
	errors    uint64
	lastError atomic.Value
	mu        sync.Mutex
	nextLogAt time.Time
}

type oscForwardTarget struct {
	label string
	conn  *net.UDPConn
}

func newOSCForwarder(cfg appcore.AutoCaptureOSCConfig, receiveAddr *net.UDPAddr, logPath string, trace func(LogEntry)) *oscForwarder {
	cfg.Forward.Normalize()
	forwarder := &oscForwarder{
		mode:    cfg.Forward.Mode,
		logPath: logPath,
		trace:   trace,
	}
	if !cfg.Forward.Enabled {
		appcore.AppendDiagnosticLog(logPath, "auto-capture osc forward disabled")
		return forwarder
	}
	for _, target := range cfg.Forward.Targets {
		target.Normalize()
		if target.Port <= 0 || target.Port > 65535 {
			appcore.AppendDiagnosticLog(logPath, "auto-capture osc forward target skipped: host=%q port=%d reason=%q", target.Host, target.Port, "invalid_port")
			continue
		}
		addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf("%s:%d", target.Host, target.Port))
		if err != nil {
			appcore.AppendDiagnosticLog(logPath, "auto-capture osc forward target skipped: host=%q port=%d reason=%q err=%v", target.Host, target.Port, "resolve_error", err)
			continue
		}
		if sameOSCForwardEndpoint(receiveAddr, addr) {
			appcore.AppendDiagnosticLog(logPath, "auto-capture osc forward target skipped: target=%s receive=%s reason=%q", addr.String(), receiveAddr.String(), "self_forward")
			continue
		}
		conn, err := net.DialUDP("udp", nil, addr)
		if err != nil {
			appcore.AppendDiagnosticLog(logPath, "auto-capture osc forward target skipped: target=%s reason=%q err=%v", addr.String(), "dial_error", err)
			continue
		}
		forwarder.targets = append(forwarder.targets, oscForwardTarget{label: addr.String(), conn: conn})
	}
	appcore.AppendDiagnosticLog(logPath, "auto-capture osc forward start: enabled=%t mode=%q targets=%d configured=%d", cfg.Forward.Enabled, forwarder.mode, len(forwarder.targets), len(cfg.Forward.Targets))
	if len(forwarder.targets) == 0 {
		appcore.AppendDiagnosticLog(logPath, "auto-capture osc forward warning: no active targets")
	}
	return forwarder
}

func (f *oscForwarder) Forward(packet []byte, address string, handledByClipForVRChat bool) {
	if f == nil || len(f.targets) == 0 {
		return
	}
	if f.mode == appcore.OSCForwardModeUnhandledOnly && handledByClipForVRChat {
		f.emit(LogEntry{
			Direction: "forward",
			Address:   address,
			Status:    "skipped",
			Error:     "handled_by_clipforvrchat",
		})
		f.logSummary(address)
		return
	}
	for _, target := range f.targets {
		if _, err := target.conn.Write(packet); err != nil {
			atomic.AddUint64(&f.errors, 1)
			f.lastError.Store(fmt.Sprintf("target=%s address=%s err=%v", target.label, address, err))
			f.emit(LogEntry{
				Direction: "forward",
				Address:   address,
				Target:    target.label,
				Status:    "error",
				Error:     err.Error(),
			})
			continue
		}
		atomic.AddUint64(&f.forwarded, 1)
		f.emit(LogEntry{
			Direction: "forward",
			Address:   address,
			Target:    target.label,
			Status:    "ok",
		})
	}
	f.logSummary(address)
}

func (f *oscForwarder) emit(entry LogEntry) {
	if f == nil || f.trace == nil {
		return
	}
	f.trace(entry)
}

func (f *oscForwarder) Close() {
	if f == nil {
		return
	}
	for _, target := range f.targets {
		_ = target.conn.Close()
	}
	if len(f.targets) > 0 {
		lastErr, _ := f.lastError.Load().(string)
		appcore.AppendDiagnosticLog(f.logPath, "auto-capture osc forward stop: targets=%d forwarded=%d errors=%d last_error=%q", len(f.targets), atomic.LoadUint64(&f.forwarded), atomic.LoadUint64(&f.errors), lastErr)
	}
}

func (f *oscForwarder) logSummary(address string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	if !f.nextLogAt.IsZero() && now.Before(f.nextLogAt) {
		return
	}
	lastErr, _ := f.lastError.Load().(string)
	appcore.AppendDiagnosticLog(f.logPath, "auto-capture osc forward summary: mode=%q targets=%d forwarded=%d errors=%d last_address=%q last_error=%q", f.mode, len(f.targets), atomic.LoadUint64(&f.forwarded), atomic.LoadUint64(&f.errors), address, lastErr)
	f.nextLogAt = now.Add(10 * time.Second)
}

func sameOSCForwardEndpoint(a *net.UDPAddr, b *net.UDPAddr) bool {
	if a == nil || b == nil || a.Port != b.Port {
		return false
	}
	if a.IP == nil || a.IP.IsUnspecified() {
		return b.IP == nil || b.IP.IsLoopback() || b.IP.IsUnspecified() || isLocalInterfaceIP(b.IP)
	}
	if b.IP == nil || b.IP.IsUnspecified() {
		return a.IP.IsLoopback() || a.IP.IsUnspecified()
	}
	if a.IP.IsLoopback() && b.IP.IsLoopback() {
		return true
	}
	return a.IP.Equal(b.IP)
}

func isLocalInterfaceIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range interfaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var candidate net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				candidate = v.IP
			case *net.IPAddr:
				candidate = v.IP
			}
			if candidate != nil && candidate.Equal(ip) {
				return true
			}
		}
	}
	return false
}
