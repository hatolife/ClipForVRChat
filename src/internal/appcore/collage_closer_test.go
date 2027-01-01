package appcore

import (
	"encoding/json"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func TestDollyCloserGeometry(t *testing.T) {
	for _, tc := range []struct {
		x, yaw, want float64
	}{
		{1, 90, .5}, {1.6, 90, 1.04}, {4, 90, 1.1}, {1.6, 450, 1.04},
		{.91, 90, 0}, {1.6, 45, 0}, {1.6, 270, 0},
	} {
		v := CameraViewConfig{CoordinateSpace: "world"}
		v.Pose.Rotation.Y = tc.yaw
		got, ok := closerDollyPosition(v, CameraVector3Config{X: tc.x})
		if ok != (tc.want > 0) || cameraDistance(got, CameraVector3Config{X: tc.want}) > 1e-6 {
			t.Errorf("case %+v got %+v, ok=%v", tc, got, ok)
		}
	}
	base := collage.PanelLight{Samples: 4096, Mean: 1.39, DarkRatio: .999, StdDev: 1.06}
	if !nearlyBlackPanel(base) {
		t.Fatal("missed dark crop")
	}
	for _, field := range []string{"samples", "mean", "ratio", "contrast"} {
		l := base
		switch field {
		case "samples":
			l.Samples = 1023
		case "mean":
			l.Mean = 3
		case "ratio":
			l.DarkRatio = .98
		case "contrast":
			l.StdDev = 2
		}
		if nearlyBlackPanel(l) {
			t.Fatal("unexpected extra trial", field)
		}
	}
}

func TestDollyCloserAfterPersistentOcclusion(t *testing.T) {
	for _, mode := range []string{"recover", "persistent", "only first clear", "one crop dark", "read failed", "no head", "off axis", "local", "tracking off", "detail at start", "detail on recheck", "detail after move", "first move works"} {
		t.Run(mode, func(t *testing.T) {
			shot, plan, images := fixedFixture(t, "abb")
			v := &shot.Views[1]
			v.Pose.Position = CameraVector3Config{Y: .35, Z: -1.6}
			v.Pose.Rotation = CameraVector3Config{X: 12}
			v.LookAtMe = boolStatePtr(mode != "tracking off")
			if mode == "local" {
				v.CoordinateSpace = "player_local"
			}
			headQueries := 0
			shot.Camera.Head = func() (CameraPoseConfig, bool) {
				headQueries++
				var pose CameraPoseConfig
				if mode == "off axis" {
					pose.Position.X = 3
				}
				return pose, mode != "no head"
			}
			orig := slices.Clone(shot.Views)
			other := images[0]
			dark, detail, light := fixedImage(1, 2), fixedImage(0, 5), fixedImage(70, 110)
			images[1], images[2] = dark, dark
			if mode == "detail at start" {
				images[2] = detail
			}
			original := slices.Clone(images)
			n := 0
			read := func(path string, idx []int, after int64) (dollySamples, error) {
				n++
				if !slices.Equal(idx, []int{1, 2}) || n > 3 || (path == "") != (n == 1) {
					t.Fatal("wrong request", idx, n)
				}
				if n > 1 {
					b, err := os.ReadFile(path)
					var pts []dollyPoint
					if err != nil || json.Unmarshal(b, &pts) != nil || len(pts) != 4 || pts[0] != pts[1] || pts[2] != pts[3] || pts[2].Rotation.X != 12 || pts[0].Position != (dollyVector{}) {
						t.Fatal("unexpected trial path", err, pts)
					}
					if n == 2 {
						if math.Abs(pts[2].Position.Z+1.25) > 1e-5 || math.Abs(pts[2].Position.Y-.80) > 1e-5 {
							t.Fatal("initial correction changed", pts[2])
						}
					} else if z, y := pts[2].Position.Z, pts[2].Position.Y; z < -.58 || z > -.54 || y < .11 || y > .15 {
						t.Fatal("expected approach along original axis", pts[2])
					}
				}
				s := dollySamples{[]image.Image{dark, dark}, []image.Image{dark, dark}, int64(30 + n*10)}
				if n == 1 && mode == "detail on recheck" || n == 2 && mode == "detail after move" {
					s.second[1] = detail
				}
				if n == 2 && mode == "first move works" || n == 3 && mode != "persistent" {
					s.first = []image.Image{light, light}
					if mode != "only first clear" {
						s.second = []image.Image{light, light}
					}
					if mode == "one crop dark" {
						s.second[1] = dark
					}
					if mode == "read failed" {
						return dollySamples{}, io.ErrUnexpectedEOF
					}
				}
				return s, nil
			}
			end, err := shot.recoverPanels(t.Context(), "", plan, images, 30, 0, read)
			want := 2
			switch mode {
			case "recover", "persistent", "only first clear", "one crop dark", "read failed":
				want = 3
			}
			if err != nil || n != want || headQueries > 1 || images[0] != other || !slices.Equal(shot.Views, orig) {
				t.Fatal(mode, n, headQueries, err)
			}
			if mode == "recover" || mode == "first move works" {
				if images[1] != light || images[2] != light || end != int64(30+n*10) || len(shot.adjusted) != 2 || len(shot.retained) != 0 {
					t.Fatal("clear trial not accepted", end, shot.Feedback)
				}
			} else if !slices.Equal(images, original) || end != 30 || !slices.Equal(shot.retained, []int{1, 2}) {
				t.Fatal("original pixels or timing lost", end, shot.Feedback)
			}
			if items, e := os.ReadDir(filepath.Dir(shot.FirstPath)); e != nil || len(items) != 0 {
				t.Fatal("trial file remained", items, e)
			}
		})
	}
}

func TestDollyAlignSinglePass(t *testing.T) {
	for _, mode := range []string{"ready", "retained", "separate adjustments", "same sender", "motion", "wrong view", "dark", "missing", "stale", "slower", "lost", "short interval", "two passes"} {
		t.Run(mode, func(t *testing.T) {
			order := "abbc"
			if mode == "two passes" {
				order = "abcde"
			}
			shot, plan, images := fixedFixture(t, order)
			shot.adjusted = []int{1}
			first, last := int64(20), int64(1260)
			switch mode {
			case "retained":
				shot.retained = []int{3}
			case "separate adjustments":
				shot.adjusted = []int{0, 1}
			case "same sender":
				shot.adjusted = []int{1, 2}
			case "short interval":
				last = 118
			}
			old := slices.Clone(images)
			aligned := fixedImage(41, 91)
			next := []image.Image{aligned, aligned, aligned, aligned}
			reads := 0
			in := namedPass(func(names ...string) ([]image.Image, int64, int64, error) {
				reads++
				if len(names) != 0 || reads > 1 {
					t.Fatal("expected one full read")
				}
				switch mode {
				case "motion":
					next[0] = fixedBandImage(57, 40, 90)
				case "wrong view":
					next[3] = fixedImage(112, 161)
				case "dark":
					next[2] = fixedImage(1, 2)
				case "missing":
					next[0] = nil
				case "stale":
					return next, last, last + 5, nil
				case "slower":
					return next, 1270, 3000, nil
				case "lost":
					return nil, 0, 0, io.ErrUnexpectedEOF
				}
				return next, 1270, 1284, nil
			})
			begin, end := shot.alignCorrected(in, plan, images, first, last, "")
			switch mode {
			case "ready", "same sender", "motion":
				if begin != 1270 || end != 1284 || !slices.Equal(images, next) {
					t.Fatal("did not align", begin, end)
				}
			default:
				if begin != first || end != last || !slices.Equal(images, old) {
					t.Fatal("partial or incorrect replacement")
				}
			}
			switch mode {
			case "retained", "separate adjustments", "short interval", "two passes":
				if reads != 0 {
					t.Fatal("unneeded receiver read")
				}
			default:
				if reads != 1 {
					t.Fatal("missing read")
				}
			}
		})
	}
}
