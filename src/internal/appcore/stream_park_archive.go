package appcore

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// VRChat creates a file on each Export, even when the parked route has
// not changed. Keep the first confirmed backup for this app session.
// Never scan or prune a directory, or use an OSC-supplied path for removal.
type StreamParkArchive struct {
	mu       sync.Mutex
	retained string
}

const parkExportName = "VRChat_CameraPath_World_2006-01-02_15-04-05.json"

type parkExportCheck struct {
	retained   string
	candidates []string
}

func (a *StreamParkArchive) beforeExport(now time.Time) parkExportCheck {
	if a == nil {
		return parkExportCheck{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	check := parkExportCheck{retained: a.retained}
	if a.retained == "" {
		return check
	}
	// Only names that we know were absent immediately before this request.
	// An export takes up to 1.5 seconds and can cross two second boundaries.
	for i := 0; i <= 2; i++ {
		candidate := filepath.Join(filepath.Dir(a.retained), now.Add(time.Duration(i)*time.Second).Format(parkExportName))
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			check.candidates = append(check.candidates, candidate)
		}
	}
	return check
}

func (a *StreamParkArchive) keepBackup(check parkExportCheck, path string, data []byte) {
	if a == nil || len(data) == 0 {
		return
	}
	path = localDollyExportPath(path)
	if _, err := time.ParseInLocation(parkExportName, filepath.Base(path), time.Local); err != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if check.retained != a.retained {
		return
	}
	previous := a.retained
	a.retained = path
	if previous == "" || path == previous {
		return
	}
	for _, candidate := range check.candidates {
		if path != candidate {
			continue
		}
		root, err := os.OpenRoot(filepath.Dir(previous))
		if err != nil {
			return
		}
		defer root.Close()
		prior, old := checkedParkCopy(root, filepath.Base(previous), data)
		current, newCopy := checkedParkCopy(root, filepath.Base(candidate), data)
		if !old || !newCopy || os.SameFile(prior, current) {
			return
		}
		if root.Remove(filepath.Base(candidate)) == nil {
			a.retained = previous
		}
		return
	}
}

func checkedParkCopy(root *os.Root, name string, data []byte) (os.FileInfo, bool) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
		return nil, false
	}
	b, err := root.ReadFile(name)
	if err != nil || !bytes.Equal(b, data) {
		return nil, false
	}
	after, err := root.Lstat(name)
	return info, err == nil && os.SameFile(info, after) && info.ModTime().Equal(after.ModTime())
}
