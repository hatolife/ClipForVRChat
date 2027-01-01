package appcore

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	vrchatLogTimeLayout = "2006.01.02 15:04:05"
	// ログの最終行からこの時間を過ぎた写真は、VRChat終了後のものとみなして場所を付けない。
	vrchatLogOpenEndGrace = 10 * time.Minute
	maxVRChatLogFiles     = 12
)

var vrchatPhotoNamePattern = regexp.MustCompile(`(\d{4}-\d{2}-\d{2})_(\d{2}-\d{2}-\d{2})`)

// imageTakenAt は撮影時刻を返す。VRChatのファイル名、更新時刻、現在時刻の順に使う。
func imageTakenAt(path string, clipboardInput bool) string {
	if !clipboardInput {
		if strings.HasPrefix(filepath.Base(path), "VRChat_") {
			if m := vrchatPhotoNamePattern.FindStringSubmatch(filepath.Base(path)); m != nil {
				if t, err := time.ParseInLocation("2006-01-02_15-04-05", m[1]+"_"+m[2], time.Local); err == nil {
					return t.Format(time.RFC3339)
				}
			}
		}
		if info, err := os.Stat(path); err == nil {
			return info.ModTime().Format(time.RFC3339)
		}
	}
	return time.Now().Format(time.RFC3339)
}

type vrchatStay struct {
	name string
	from time.Time
	to   time.Time // ゼロ値はまだ居ることを表す。
}

type vrchatVisit struct {
	worldID   string
	worldName string
	start     time.Time
	end       time.Time
	stays     []vrchatStay
}

type vrchatLogCacheEntry struct {
	size    int64
	modTime time.Time
	visits  []vrchatVisit
}

var (
	vrchatLogCacheMu sync.Mutex
	vrchatLogCache   = map[string]vrchatLogCacheEntry{}
)

// AnnotateResultsWithVRChatContext はVRChatのログから、撮影時刻に居たワールドと同席者の表示名を補う。
// ログの読み取りがOFFの場合と、場所を特定できない場合は何もしない。
func AnnotateResultsWithVRChatContext(cfg Config, results []Result) {
	presence := cfg.AutoCapture.Presence
	if !presence.WatchOutputLog {
		return
	}
	var visits []vrchatVisit
	loaded := false
	for i := range results {
		if results[i].Error != "" || results[i].TakenAt == "" || !resultHasVRChatContext(results[i]) {
			continue
		}
		takenAt, err := time.Parse(time.RFC3339, results[i].TakenAt)
		if err != nil {
			continue
		}
		if !loaded {
			visits = loadVRChatVisits(presence.OutputLogDirectory)
			loaded = true
		}
		visit, ok := findVRChatVisit(visits, takenAt)
		if !ok {
			continue
		}
		results[i].WorldID = visit.worldID
		results[i].WorldName = visit.worldName
		results[i].WorldJoinedAt = visit.start.Format(time.RFC3339)
		results[i].Users = visit.usersAt(takenAt)
	}
}

// resultHasVRChatContext は手で入れた画像のうち、VRChatの写真ではないものを除く。
func resultHasVRChatContext(result Result) bool {
	if result.Kind == SourcePhoto || result.Kind == SourceScreenshot || result.Kind == SourceAutoCapture {
		return true
	}
	return strings.HasPrefix(filepath.Base(result.SourcePath), "VRChat_")
}

func findVRChatVisit(visits []vrchatVisit, at time.Time) (vrchatVisit, bool) {
	for i := len(visits) - 1; i >= 0; i-- {
		if !at.Before(visits[i].start) {
			return visits[i], !at.After(visits[i].end)
		}
	}
	return vrchatVisit{}, false
}

func (v vrchatVisit) usersAt(at time.Time) []string {
	seen := map[string]bool{}
	users := []string{}
	for _, stay := range v.stays {
		if at.Before(stay.from) || (!stay.to.IsZero() && at.After(stay.to)) || seen[stay.name] {
			continue
		}
		seen[stay.name] = true
		users = append(users, stay.name)
	}
	sort.Slice(users, func(i, j int) bool { return strings.ToLower(users[i]) < strings.ToLower(users[j]) })
	return users
}

func loadVRChatVisits(dir string) []vrchatVisit {
	paths := []string{}
	for _, candidate := range vrchatLogDirectoryCandidates(dir) {
		if found, err := filepath.Glob(filepath.Join(candidate, "output_log_*.txt")); err == nil {
			paths = append(paths, found...)
		}
	}
	type logFile struct {
		path string
		info os.FileInfo
	}
	files := make([]logFile, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && !seen[path] {
			seen[path] = true
			files = append(files, logFile{path, info})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].info.ModTime().After(files[j].info.ModTime()) })
	if len(files) > maxVRChatLogFiles {
		files = files[:maxVRChatLogFiles]
	}
	vrchatLogCacheMu.Lock()
	defer vrchatLogCacheMu.Unlock()
	visits := []vrchatVisit{}
	next := make(map[string]vrchatLogCacheEntry, len(files))
	for _, file := range files {
		entry, ok := vrchatLogCache[file.path]
		if !ok || entry.size != file.info.Size() || !entry.modTime.Equal(file.info.ModTime()) {
			entry = vrchatLogCacheEntry{size: file.info.Size(), modTime: file.info.ModTime(), visits: readVRChatVisits(file.path)}
		}
		next[file.path] = entry
		visits = append(visits, entry.visits...)
	}
	vrchatLogCache = next
	sort.SliceStable(visits, func(i, j int) bool { return visits[i].start.Before(visits[j].start) })
	return visits
}

func readVRChatVisits(path string) []vrchatVisit {
	file, err := os.Open(path) // #nosec G304 -- VRChat output log path is configured by the local user.
	if err != nil {
		return nil
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	return parseVRChatVisits(func() (string, bool) {
		if !scanner.Scan() {
			return "", false
		}
		return scanner.Text(), true
	})
}

func parseVRChatVisits(nextLine func() (string, bool)) []vrchatVisit {
	visits := []vrchatVisit{}
	var current *vrchatVisit
	var last time.Time
	self := ""
	finish := func(at time.Time) {
		if current == nil {
			return
		}
		current.end = at
		stays := current.stays[:0]
		for _, stay := range current.stays {
			if stay.name != self {
				stays = append(stays, stay)
			}
		}
		current.stays = stays
		visits = append(visits, *current)
		current = nil
	}
	for {
		line, ok := nextLine()
		if !ok {
			break
		}
		stamp := extractLogTime(line)
		if stamp == "" {
			continue
		}
		at, err := time.ParseInLocation(vrchatLogTimeLayout, stamp, time.Local)
		if err != nil {
			continue
		}
		last = at
		switch {
		case strings.Contains(line, "User Authenticated: "):
			self = vrchatPlayerName(line, "User Authenticated: ")
		case strings.Contains(line, "] Entering Room: "):
			finish(at)
			_, name, _ := strings.Cut(line, "] Entering Room: ")
			current = &vrchatVisit{worldName: strings.TrimSpace(name), start: at}
		case strings.Contains(line, "] Joining wrld_"):
			if current == nil || current.worldID != "" {
				finish(at)
				current = &vrchatVisit{start: at}
			}
			current.worldID = parseVRChatWorldMetadata(line).WorldID
		case strings.Contains(line, "] OnLeftRoom"):
			finish(at)
		// ワールドのスクリプトが出力する同名のイベントは同席者に含めない。
		case current != nil && strings.Contains(line, "[Behaviour] OnPlayerJoined "):
			if name := vrchatPlayerName(line, "OnPlayerJoined "); name != "" {
				current.stays = append(current.stays, vrchatStay{name: name, from: at})
			}
		case current != nil && strings.Contains(line, "[Behaviour] OnPlayerLeft "):
			name := vrchatPlayerName(line, "OnPlayerLeft ")
			for i := len(current.stays) - 1; i >= 0; i-- {
				if current.stays[i].name == name && current.stays[i].to.IsZero() {
					current.stays[i].to = at
					break
				}
			}
		}
	}
	finish(last.Add(vrchatLogOpenEndGrace))
	return visits
}

func vrchatPlayerName(line string, marker string) string {
	_, name, _ := strings.Cut(line, marker)
	if i := strings.LastIndex(name, " (usr_"); i >= 0 {
		name = name[:i]
	}
	return strings.TrimSpace(name)
}

// resizeAutoCaptureImage は上限を超える画像を縮小して自動撮影の保存先へ置き、使う画像のパスを返す。
// 保存先の中の画像は置き換え、VRChatの写真フォルダにある元の写真は変更しない。
func resizeAutoCaptureImage(cfg Config, path string) (string, error) {
	img, format, err := DecodeImageFile(path)
	if err != nil {
		return "", err
	}
	resized := ResizeToFit(img, cfg.Image.MaxWidth, cfg.Image.MaxHeight)
	if resized.Bounds() == img.Bounds() {
		return path, nil
	}
	if format != "png" {
		format = "jpg"
	}
	encoded, err := EncodeImage(resized, format, cfg.Image.JPEGQuality)
	if err != nil {
		return "", err
	}
	target := path
	outputDir := cfg.AutoCapture.Output.Directory
	if ResolveManagedHistoryOutputPath(path, outputDir, outputDir) == "" || !strings.EqualFold(filepath.Ext(path), encoded.Extension) {
		base := filepath.Base(path)
		target = filepath.Join(outputDir, strings.TrimSuffix(base, filepath.Ext(base))+cfg.Image.Suffix+encoded.Extension)
		if err := os.MkdirAll(outputDir, privateDirMode); err != nil {
			return "", err
		}
	}
	return target, WritePrivateFile(target, encoded.Data)
}
