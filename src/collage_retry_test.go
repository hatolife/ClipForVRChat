package main

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/appcore"
	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func TestTemporaryDollyRetryRoutes(t *testing.T) {
	cfg := appcore.DefaultConfig()
	cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 3
	a := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{Config: cfg, Mode: ModeResults})
	dir := t.TempDir()
	ids := []string{"a", "b", "c", "d", "e", "a", "f"}
	plan := appcore.PlanFixedDolly(ids)
	var views []appcore.CameraViewConfig
	for i, id := range []string{"a", "b", "c", "d", "e", "f"} {
		v := appcore.CameraViewConfig{ID: id, CoordinateSpace: "player_local"}
		v.Pose.Position.Z = float64(i + 1)
		if id == "c" {
			v.CoordinateSpace = "world"
		}
		views = append(views, v)
	}
	saved := slices.Clone(views)
	prepare := func(native bool) temporaryDollyRoutes {
		t.Helper()
		r, err := a.temporaryRoutes(cfg, dir, views, ids, plan, native)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	receiveAvatarBeacon(a, time.Now())
	first := prepare(false)
	receiveOSCFloats(a, time.Now(), "/avatar/parameters/avatar_beacon/coord/x", .85)
	receiveOSCFloats(a, time.Now(), "/avatar/parameters/avatar_beacon/forward/z", .4)
	second := prepare(false)
	basis, err := a.link.FreshPlayerBasis(cfg)
	if err != nil || first.basis == nil || second.basis == nil || *first.basis == basis || *second.basis != basis {
		t.Fatal("expected a new player pose", err)
	}
	if first.first.Path == second.first.Path || first.second.Path == second.second.Path {
		t.Fatal("route in use was overwritten")
	}
	first.remove()
	check := func(path string, order []string) {
		t.Helper()
		type point struct {
			Position, Rotation appcore.CameraVector3Config
			IsLocal            bool
		}
		var points []point
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(data, &points); err != nil || len(points) != 2*len(order) {
			t.Fatal(err, len(points))
		}
		for i, id := range order {
			index := slices.IndexFunc(saved, func(v appcore.CameraViewConfig) bool { return v.ID == id })
			v := saved[index]
			want := v.Pose
			if v.CoordinateSpace == "player_local" {
				want = appcore.TransformPlayerLocalPose(basis, want)
			}
			p := points[2*i]
			if p.IsLocal || p.Position != want.Position || p.Rotation != want.Rotation || points[2*i+1] != p || second.views[index].Pose != want {
				t.Fatalf("wrong pose for %s: %+v, want %+v", id, p, want)
			}
		}
	}
	check(second.first.Path, plan.First)
	check(second.second.Path, plan.Second)
	second.remove()
	native := prepare(true)
	if native.basis != nil || !slices.Equal(native.views, saved) {
		t.Fatal("changed a native route")
	}
	native.remove()
	cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceManual
	cfg.AutoCapture.PlayerLocal.Calibrated = true
	cfg.AutoCapture.PlayerLocal.BasisPose.Position.X = 12
	manual := prepare(false)
	if manual.basis != nil || manual.views[0].Pose != appcore.TransformPlayerLocalPose(cfg.AutoCapture.PlayerLocal.BasisPose, saved[0].Pose) {
		t.Fatal("lost manual calibration")
	}
	manual.remove()
	if !slices.Equal(saved, views) {
		t.Fatal("mutated the original relative positions")
	}
	plan.Second[0] = "missing"
	if _, err := a.temporaryRoutes(cfg, dir, views, ids, plan, false); err == nil {
		t.Fatal("missing route accepted")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) > 0 {
		t.Fatal("temporary routes leaked", files, err)
	}
}

// Run with the isolated OSC listener and Spout stand-in from TestCollageTemporaryDirect.
func testDollyRetryAfterPlayerMove(t *testing.T, cfg appcore.Config, layout collage.Layout) {
	cfg.AutoCapture.PlayerLocal.BasisSource = appcore.PlayerLocalBasisSourceAvatarOSC
	cfg.AutoCapture.PlayerLocal.AvatarOSC.FreshnessSec = 10
	app := NewApp(filepath.Join(t.TempDir(), "config.json"), UIState{Config: cfg, Mode: ModeResults})
	app.ctx = t.Context()
	receiveAvatarBeacon(app, time.Now())
	views := []appcore.CameraViewConfig{{ID: "a", CoordinateSpace: "player_local"}, {ID: "b", CoordinateSpace: "world"}}
	views[0].Pose.Position.Z = 2
	views[1].Pose.Position.Y = 3
	var target appcore.CameraVector3Config
	var routes []string
	plays, previews := 0, 0
	shooting := false
	t.Cleanup(appcore.SetOSCTraceHandler(func(e appcore.OSCTraceEvent) {
		if e.Direction != "send" || e.Status != "ok" {
			return
		}
		switch e.Address {
		case "/dolly/Import":
			path := strings.TrimRight(string(e.Payload), "\x00")
			var points []struct{ Position appcore.CameraVector3Config }
			data, err := os.ReadFile(path)
			if err != nil || json.Unmarshal(data, &points) != nil {
				t.Fatal("invalid route", err)
			}
			shooting = len(points) == 4
			if !shooting {
				for _, active := range routes {
					if _, err := os.Stat(active); err != nil {
						t.Fatal("route removed before parking", err)
					}
				}
				return
			}
			basis, err := app.link.FreshPlayerBasis(cfg)
			if err != nil {
				t.Fatal(err)
			}
			want := appcore.TransformPlayerLocalPose(basis, views[0].Pose)
			if points[0].Position != want.Position || points[2].Position != views[1].Pose.Position {
				t.Fatal("outdated or shifted target")
			}
			if len(routes) > 0 && target == want.Position {
				t.Fatal("reused old coordinates")
			}
			target = want.Position
			routes = append(routes, path)
		case "/dolly/Play":
			if !shooting || e.TypeTags != ",T" {
				return
			}
			plays++
			// A response can arrive while the client is still sending Play.
			p := target
			if plays == 1 {
				receiveOSCFloats(app, time.Now(), "/avatar/parameters/avatar_beacon/coord/x", .81)
				p.X += 9.4
			}
			receiveOSCFloats(app, time.Now(), "/usercamera/Pose", float32(p.X), float32(p.Y), float32(p.Z), 0, 0, 0)
		case "/dolly/Export":
			t.Fatal("unexpected extra backup")
		}
	}))
	var frame CollageFrame
	img, _, err := app.fixedDollyImage(t.Context(), cfg, layout, views, false, true, true, &frame, func([]image.Image) { previews++ })
	if err != nil || img == nil || plays != 2 || previews != 1 || len(routes) != 2 || routes[0] == routes[1] {
		t.Fatal("unexpected replay", err, plays, previews, len(routes))
	}
	for _, p := range routes {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("temporary file left after parking", err)
		}
	}
}
