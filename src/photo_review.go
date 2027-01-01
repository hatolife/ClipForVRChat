package main

import (
	"crypto/rand"
	"errors"
	"strings"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
)

// One page belongs to one active watcher. Replacing the settings or the
// review invalidates old selections, even when the photo names match.
type photoReviewState struct {
	baseline *appcore.PhotoBaseline
	items    map[string]appcore.ReviewPhoto
}

var errReviewChanged = errors.New("写真の監視設定または確認中の一覧が変わりました。もう一度確認してください")

func (a *App) reviewConfig() (appcore.Config, *appcore.PhotoBaseline, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.photoWatcherCancel == nil || a.autoCaptureLiveConfig == nil || !a.autoCaptureLiveConfig.AutoPhoto.Enabled || a.photoBaseline == nil || a.watcherCtx == nil || a.watcherCtx.Err() != nil {
		return appcore.Config{}, nil, errReviewChanged
	}
	return *a.autoCaptureLiveConfig, a.photoBaseline, nil
}

func (a *App) ReviewVRChatPhotos(page int) (appcore.PhotoReview, error) {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	a.photoReview = photoReviewState{}
	cfg, baseline, err := a.reviewConfig()
	if err != nil {
		return appcore.PhotoReview{}, err
	}
	history, err := a.GetHistory()
	if err != nil {
		return appcore.PhotoReview{}, err
	}
	review, err := baseline.Review(cfg, history, page)
	if err != nil {
		return appcore.PhotoReview{}, err
	}
	if _, current, err := a.reviewConfig(); err != nil || current != baseline {
		return appcore.PhotoReview{}, errReviewChanged
	}
	a.photoReview = photoReviewState{baseline: baseline, items: map[string]appcore.ReviewPhoto{}}
	for i := range review.Photos {
		p := &review.Photos[i]
		p.ID = rand.Text()
		a.photoReview.items[p.ID] = *p
	}
	return review, nil
}

// The client submits only a previously displayed ID, never new settings or
// a path. Consume each ID before processing, including on a partial failure.
func (a *App) ProcessReviewedPhoto(id string) error {
	a.reviewMu.Lock()
	defer a.reviewMu.Unlock()
	cfg, baseline, err := a.reviewConfig()
	p, ok := a.photoReview.items[id]
	if err != nil || !ok || baseline != a.photoReview.baseline {
		return errReviewChanged
	}
	delete(a.photoReview.items, id)
	history, err := a.GetHistory()
	if err != nil {
		return err
	}
	result, err := p.Process(cfg, history)
	if err != nil {
		return err
	}
	if result.Error != "" {
		return errors.New(result.Error)
	}
	results := []appcore.Result{result}
	if err := copySingleURLIfNeeded(cfg.ForSource(appcore.SourcePhoto), results); err != nil {
		appcore.AppendDiagnosticLog(appcore.DiagnosticLogPath(a.configPath), "photo review url copy failed: %v", err)
	}
	appcore.AnnotateResultsWithVRChatContext(cfg, results)
	a.mu.Lock()
	defer a.mu.Unlock()
	if appcore.ResultHasUserVisibleWork(result) {
		history, err = cfg.HistoryOutputs().AddResults(appcore.HistoryPath(a.configPath), results)
		if err != nil {
			if strings.TrimSpace(result.DiscordMessageID) != "" {
				return errors.New("Discordには投稿済みですが、履歴を保存できませんでした。再投稿しないでください")
			}
			return err
		}
		a.state.History = history
		a.state.Results = append(results, a.state.Results...)
	}
	a.emit("auto-photo:result", appcore.AutoPhotoEvent{Path: result.SourcePath, Result: results[0]})
	return nil
}
