package main

import (
	"container/list"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

const (
	photoRoutePrefix     = "/clip-photo/"
	defaultPhotoWidth    = 640
	maxPhotoWidth        = 1600
	photoJPEGQuality     = 85
	photoCacheMaxBytes   = 96 << 20
	photoDecodeParallels = 2
)

type photoCacheItem struct {
	key  string
	data []byte
}

// photoHandler は履歴に載っている画像だけを、表示用に縮小して画面へ渡す。
type photoHandler struct {
	historyPath string
	configPath  string
	decodeSlots chan struct{}

	mu         sync.Mutex
	historyAt  time.Time
	historyLen int64
	paths      map[string]string
	cache      map[string]*list.Element
	order      *list.List
	cacheBytes int
}

func newPhotoHandler(configPath string) *photoHandler {
	return &photoHandler{
		historyPath: appcore.HistoryPath(configPath),
		configPath:  configPath,
		decodeSlots: make(chan struct{}, photoDecodeParallels),
		cache:       map[string]*list.Element{},
		order:       list.New(),
	}
}

func (h *photoHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutPrefix(r.URL.Path, photoRoutePrefix)
	if !ok || id == "" || r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	path := h.pathForID(id)
	if path == "" {
		http.NotFound(w, r)
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	width, err := strconv.Atoi(r.URL.Query().Get("w"))
	if err != nil || width <= 0 {
		width = defaultPhotoWidth
	}
	width = min(width, maxPhotoWidth)
	key := fmt.Sprintf("%s|%d|%d|%d", path, width, info.Size(), info.ModTime().UnixNano())
	data, ok := h.cached(key)
	if !ok {
		h.decodeSlots <- struct{}{}
		data, err = renderPhoto(path, width)
		<-h.decodeSlots
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.store(key, data)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

func renderPhoto(path string, width int) ([]byte, error) {
	img, _, err := appcore.DecodeImageFile(path)
	if err != nil {
		return nil, err
	}
	encoded, err := appcore.EncodeImage(appcore.ResizeToFit(img, width, width), "jpg", photoJPEGQuality)
	if err != nil {
		return nil, err
	}
	return encoded.Data, nil
}

// pathForID は履歴ファイルが変わったときだけ読み直し、IDに対応する実在の画像を返す。
func (h *photoHandler) pathForID(id string) string {
	info, err := os.Stat(h.historyPath)
	if err != nil {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.paths == nil || !info.ModTime().Equal(h.historyAt) || info.Size() != h.historyLen {
		history, err := appcore.LoadHistory(h.historyPath)
		if err != nil {
			return ""
		}
		h.paths = make(map[string]string, len(history))
		for _, entry := range history {
			if path := historyImagePath(h.configPath, entry); path != "" {
				h.paths[entry.ID] = path
			}
		}
		h.historyAt, h.historyLen = info.ModTime(), info.Size()
	}
	return h.paths[id]
}

func (h *photoHandler) cached(key string) ([]byte, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	element, ok := h.cache[key]
	if !ok {
		return nil, false
	}
	h.order.MoveToFront(element)
	return element.Value.(photoCacheItem).data, true
}

func (h *photoHandler) store(key string, data []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.cache[key]; ok {
		return
	}
	h.cache[key] = h.order.PushFront(photoCacheItem{key: key, data: data})
	h.cacheBytes += len(data)
	for h.cacheBytes > photoCacheMaxBytes && h.order.Len() > 1 {
		oldest := h.order.Remove(h.order.Back()).(photoCacheItem)
		delete(h.cache, oldest.key)
		h.cacheBytes -= len(oldest.data)
	}
}
