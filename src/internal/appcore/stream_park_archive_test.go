package appcore

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStreamParkArchiveKeepsExistingAndEditedFiles(t *testing.T) {
	for _, name := range []string{"duplicate", "present before request", "other folder", "modified contents", "different export", "missing first", "modified first", "other filename", "too late", "hard link"} {
		t.Run(name, func(t *testing.T) {
			var archive StreamParkArchive
			dir := t.TempDir()
			now := time.Date(2027, 1, 1, 23, 59, 59, 0, time.Local)
			first := filepath.Join(dir, now.Add(-time.Minute).Format(parkExportName))
			second := filepath.Join(dir, now.Add(time.Second).Format(parkExportName))
			data := exportedParkingData(t, nil)
			write := func(path string, b []byte) {
				if err := os.WriteFile(path, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(first, data)
			archive.keepBackup(archive.beforeExport(now.Add(-time.Minute)), first, data)
			if name == "present before request" {
				write(second, data)
			}
			check := archive.beforeExport(now)
			changed := append([]byte(" "), data...)
			switch name {
			case "other folder":
				second = filepath.Join(t.TempDir(), filepath.Base(second))
			case "other filename":
				second = filepath.Join(dir, "not-a-probe.json")
			case "too late":
				second = filepath.Join(dir, now.Add(10*time.Second).Format(parkExportName))
			case "missing first":
				if err := os.Remove(first); err != nil {
					t.Fatal(err)
				}
			case "modified first":
				write(first, changed)
			}
			switch name {
			case "hard link":
				if err := os.Link(first, second); err != nil {
					t.Skip(err)
				}
			case "modified contents":
				write(second, changed)
			case "different export":
				data = changed
				write(second, data)
			default:
				write(second, data)
			}
			if name != "missing first" {
				initial, err := os.ReadFile(first)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					b, e := os.ReadFile(first)
					if e != nil || !bytes.Equal(b, initial) {
						t.Fatal("lost original")
					}
				}()
			}
			archive.keepBackup(check, second, data)
			_, err := os.Stat(second)
			if name == "duplicate" {
				if !os.IsNotExist(err) || archive.retained != first {
					t.Fatalf("duplicate retained: %v", err)
				}
			} else if err != nil {
				t.Fatalf("removed a protected file: %v", err)
			}
		})
	}
}
