package appcore

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

type schedulerRecord struct {
	phases   []string
	captures int
	skipped  error
}

func runSchedulerForTest(t *testing.T, ctx context.Context, schedule AutoCaptureScheduleConfig, ready error, afterCapture func(count int)) schedulerRecord {
	t.Helper()
	var record schedulerRecord
	AutoCaptureScheduler{
		Schedule:     schedule,
		LogPath:      filepath.Join(t.TempDir(), "app.log"),
		Ready:        func(context.Context) error { return ready },
		StartSkipped: func(err error) { record.skipped = err },
		Capture: func(context.Context) {
			record.captures++
			if afterCapture != nil {
				afterCapture(record.captures)
			}
		},
		Progress: func(progress AutoCaptureProgress) { record.phases = append(record.phases, progress.Phase) },
	}.Run(ctx)
	return record
}

func TestAutoCaptureSchedulerStopsAtMaxBatches(t *testing.T) {
	record := runSchedulerForTest(t, context.Background(), AutoCaptureScheduleConfig{CaptureOnStart: true, CaptureIntervalSec: 1, MaxBatches: 1}, nil, nil)
	if record.captures != 1 || record.skipped != nil {
		t.Fatalf("record = %+v", record)
	}
	if len(record.phases) != 2 || record.phases[0] != AutoCapturePhaseWaiting || record.phases[1] != AutoCapturePhaseStopped {
		t.Fatalf("phases = %v", record.phases)
	}
}

func TestAutoCaptureSchedulerContinuesAfterStartCaptureIsSkipped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	notReady := errors.New("not ready")
	record := runSchedulerForTest(t, ctx, AutoCaptureScheduleConfig{CaptureOnStart: true, CaptureIntervalSec: 1}, notReady, func(int) { cancel() })
	if record.captures != 1 || !errors.Is(record.skipped, notReady) {
		t.Fatalf("record = %+v", record)
	}
}

func TestAutoCaptureSchedulerCancelsDuringInitialDelay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	record := runSchedulerForTest(t, ctx, AutoCaptureScheduleConfig{CaptureOnStart: true, InitialDelaySec: 60}, nil, nil)
	if record.captures != 0 || len(record.phases) != 2 || record.phases[0] != AutoCapturePhasePreparing {
		t.Fatalf("record = %+v", record)
	}
}

// 最初の処理時間も撮影間隔に含める。長い撮影で逃した時刻はまとめて連写しない。
func TestScheduledCaptureCadence(t *testing.T) {
	for _, tt := range []struct {
		name     string
		skip     bool
		expected []int
	}{
		{"skip busy ticks", true, []int{0, 10, 40, 50}},
		{"one pending capture", false, []int{0, 10, 35, 45}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				start := time.Now()
				var shots []int
				schedule := AutoCaptureScheduleConfig{CaptureOnStart: true, CaptureIntervalSec: 10, SkipIfPreviousBatchRunning: tt.skip}
				runSchedulerForTest(t, ctx, schedule, nil, func(count int) {
					shots = append(shots, int(time.Since(start)/time.Second))
					switch count {
					case 1:
						time.Sleep(4 * time.Second)
					case 2:
						time.Sleep(25 * time.Second)
					case 4:
						cancel()
					}
				})
				if !slices.Equal(shots, tt.expected) {
					t.Fatalf("shot times=%v, want %v", shots, tt.expected)
				}
			})
		})
	}
}
