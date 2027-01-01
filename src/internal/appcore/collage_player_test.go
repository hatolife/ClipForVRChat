package appcore

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDollyPlayerDisplacementDuringImport(t *testing.T) {
	shot, _, _ := fixedFixture(t, "ab")
	v := shot.Views[0]
	// The camera reports exact arrival even though the subject walked away.
	shot.Camera.Pose = func() (CameraPoseConfig, time.Time, uint64) { return v.Pose, time.Now(), 5 }
	var basis, head CameraPoseConfig
	head.Position.X = 1.2
	fresh := true
	shot.Camera.Head = func() (CameraPoseConfig, bool) { return head, fresh }
	wait := func() error { return shot.waitMain(t.Context(), v.ID, shot.FirstPlayedAt, "") }
	shot.markPlay()
	if err := wait(); err != nil {
		t.Fatal("world-only path was changed", err)
	}
	shot.PlayerBasis = &basis
	shot.markPlay()
	fresh = false
	if err := wait(); !errors.Is(err, ErrDollyPlayerMoved) {
		t.Fatal("movement before playback was lost", err)
	}
	// No fresh head value: honor the last known basis.
	shot.markPlay()
	if err := wait(); err != nil {
		t.Fatal("missing head invalidated last known position", err)
	}
	fresh = true
	head.Position.X = .24
	shot.markPlay()
	if err := wait(); err != nil {
		t.Fatal("ordinary head sway", err)
	}
	head.Position.Y = .1
	if err := wait(); !errors.Is(err, ErrDollyPlayerMoved) {
		t.Fatal("movement before reading", err)
	}
	head = basis
	shot.markPlay()
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	head.Position.Z = .3
	if err := shot.checkPlayer("", "received"); !errors.Is(err, ErrDollyPlayerMoved) {
		t.Fatal("late displacement", err)
	}
}

func TestDollyPlayerPauseRespectsFirstDeadline(t *testing.T) {
	basis := CameraPoseConfig{}
	shot := DollyShot{PlayerBasis: &basis, AttemptStartedAt: time.Now()}
	samples := 0
	shot.Camera.Head = func() (CameraPoseConfig, bool) {
		samples++
		head := basis
		if samples > 1 {
			head.Position.Z = .5
		}
		return head, true
	}
	started := time.Now()
	if err := shot.WaitForPlayerPause(t.Context()); err != nil || samples < 3 || time.Since(started) < 200*time.Millisecond {
		t.Fatal("did not wait for pause", samples, err)
	}
	samples = 0
	shot.AttemptStartedAt = time.Now().Add(-3 * time.Second)
	if err := shot.WaitForPlayerPause(t.Context()); err != nil || samples != 0 {
		t.Fatal("spent an expired time budget", samples, err)
	}
	shot.AttemptStartedAt = time.Now()
	ctx, cancel := context.WithCancel(t.Context())
	shot.Camera.Head = func() (CameraPoseConfig, bool) { cancel(); return basis, true }
	if err := shot.WaitForPlayerPause(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("missed cancellation", err)
	}
	shot.Camera.Head = func() (CameraPoseConfig, bool) { samples++; return basis, false }
	if err := shot.WaitForPlayerPause(t.Context()); err != nil || samples != 1 {
		t.Fatal("waited without a live beacon", err, samples)
	}
}
