package appcore

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func fixedImage(low, high uint8) image.Image {
	return fixedBandImage(48, low, high)
}

func fixedBandImage(rows int, top, bottom uint8) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 160, 96))
	for y := range 96 {
		v := top
		if y >= rows {
			v = bottom
		}
		for x := range 160 {
			img.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	return img
}

func fixedLayout(t *testing.T, order string) (*DollyShot, collage.Layout, []image.Image) {
	t.Helper()
	ids := strings.Split(order, "")
	shot := &DollyShot{Plan: PlanFixedDolly(ids), FirstPath: filepath.Join(t.TempDir(), "prepared.json")}
	l := collage.Layout{Width: 96 * len(ids), Height: 96}
	var images []image.Image
	var path string
	for i, id := range ids {
		leaf := path
		if i < len(ids)-1 {
			l.Cuts = append(l.Cuts, collage.Cut{Path: path, Position: 1 / float64(len(ids)-i), Width: 2, Color: "#ffffff"})
			leaf += "0"
			path += "1"
		}
		l.Panels = append(l.Panels, collage.Panel{Path: leaf, Zoom: 1, View: id})
		if slices.Index(ids, id) == i {
			v := CameraViewConfig{ID: id, CoordinateSpace: "world"}
			v.Pose.Position.X = float64(i)
			v.Pose.Rotation = CameraVector3Config{X: 14, Y: 90, Z: 6}
			shot.Views = append(shot.Views, v)
		}
		images = append(images, fixedImage(40, 90))
	}
	return shot, l, images
}

func fixedFixture(t *testing.T, order string) (*DollyShot, *collage.Plan, []image.Image) {
	t.Helper()
	shot, l, images := fixedLayout(t, order)
	plan, err := l.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return shot, plan, images
}

func (shot *DollyShot) recoverPanels(ctx context.Context, log string, plan *collage.Plan, images []image.Image, end int64, pass int, read sampleDolly) (int64, error) {
	r := dollyReshoot{shot: shot, plan: plan, images: images, end: end, pass: pass, log: log, read: read}
	return r.recover(ctx)
}

func TestDollyDarkRetryPerPass(t *testing.T) {
	shot, plan, images := fixedFixture(t, "abcdefg")
	original := slices.Clone(shot.Views)
	dark, good, better := fixedImage(0, 6), fixedImage(64, 128), fixedImage(52, 150)
	images[2], images[5] = dark, nil
	initial := slices.Clone(images)
	calls := 0
	read := func(path string, indices []int, after int64) (dollySamples, error) {
		calls++
		want := 2
		got := dark
		if calls == 3 {
			want = 5
			got = better
		}
		if !slices.Equal(indices, []int{want}) {
			t.Fatal("wrong pass", indices)
		}
		if calls == 1 {
			if path != "" || after != 100 {
				t.Fatal("recheck must not switch routes", path, after)
			}
		} else {
			if calls == 2 {
				got = good
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var points []dollyPoint
			if err = json.Unmarshal(raw, &points); err != nil || len(points) != 8 {
				t.Fatal(err, len(points))
			}
			for slot := range 4 {
				pt := points[2*slot]
				x, y := float64(slot), 0.
				if calls == 3 && slot < 3 {
					x += 4
				}
				if slot == want%4 {
					x += .35
					y = .45
				}
				if points[2*slot+1] != pt || pt.PathIndex != slot || math.Abs(pt.Position.X-x) > 1e-6 || math.Abs(pt.Position.Z) > 1e-6 || pt.Position.Y != y || pt.Exposure != 0 || pt.Rotation != (dollyVector{14, 90, 6}) {
					t.Fatalf("trial changed unrelated slot or optics: %+v", pt)
				}
			}
		}
		return dollySamples{[]image.Image{got}, []image.Image{got}, after + 20}, nil
	}
	end, err := shot.recoverPanels(t.Context(), "", plan, images, 100, 0, read)
	if err != nil || end != 120 || images[2] != good || images[5] != nil || calls != 2 {
		t.Fatal(end, err, calls)
	}
	end, err = shot.recoverPanels(t.Context(), "", plan, images, 300, 1, read)
	if err != nil || end != 320 || images[5] != better || calls != 3 || !slices.Equal(shot.adjusted, []int{2, 5}) || !strings.Contains(shot.Feedback, "枠3・6は位置を補正") {
		t.Fatal(end, err, calls, shot.Feedback)
	}
	for i, src := range initial {
		if i != 2 && i != 5 && images[i] != src {
			t.Fatal("replaced an unaffected image", i)
		}
	}
	if !slices.Equal(original, shot.Views) {
		t.Fatal("changed saved poses")
	}
	entries, err := os.ReadDir(filepath.Dir(shot.FirstPath))
	if err != nil || len(entries) != 0 {
		t.Fatal("temporary path leaked", err, entries)
	}
}

func TestDollyDarkColoredObstruction(t *testing.T) {
	// A flat crop behind an obstruction can be brighter on average than a
	// clear night scene. Confirm it twice before moving the affected view.
	surface := image.NewRGBA(image.Rect(0, 0, 160, 96))
	for y := range 96 {
		for x := range 160 {
			v := uint8((x + y) % 3)
			surface.SetRGBA(x, y, color.RGBA{R: 42 + v, G: 16 + v, B: 19 + v, A: 255})
		}
	}
	for _, mode := range []string{"blocked", "transient", "detail", "same luminance", "bright", "no reference", "underexposed"} {
		t.Run(mode, func(t *testing.T) {
			shot, plan, images := fixedFixture(t, "abc")
			images[0] = surface
			want := 0
			switch mode {
			case "blocked":
				want = 2
			case "transient":
				want = 1
			case "detail":
				images[0] = fixedImage(20, 26)
			case "same luminance":
				varied := image.NewRGBA(surface.Bounds())
				for y := range 96 {
					for x := range 160 {
						c := color.RGBA{R: 100, A: 255}
						if y > 47 {
							c = color.RGBA{G: 30, A: 255}
						}
						varied.SetRGBA(x, y, c)
					}
				}
				images[0] = varied
			case "bright":
				images[0] = fixedImage(65, 65)
			case "no reference":
				images[1], images[2] = fixedImage(0, 4), surface
			case "underexposed":
				negative := -1.
				shot.Views[0].Exposure = &negative
			}
			initial := slices.Clone(images)
			calls := 0
			good := fixedImage(12, 54)
			_, err := shot.recoverPanels(t.Context(), "", plan, images, 20, 0, func(path string, ids []int, after int64) (dollySamples, error) {
				calls++
				if !slices.Equal(ids, []int{0}) || (path == "") != (calls == 1) {
					t.Fatal("unexpected route", ids, calls)
				}
				next := good
				if calls == 1 && mode == "blocked" {
					next = surface
				}
				return dollySamples{first: []image.Image{next}, second: []image.Image{next}, end: after + 30}, nil
			})
			if want > 0 {
				initial[0] = good
			}
			if err != nil || want != calls || !slices.Equal(images, initial) {
				t.Fatal(mode, err, calls, plan.PanelLight(0, images[0]))
			}
		})
	}
}

func TestDollyDarkGuards(t *testing.T) {
	dark := fixedImage(0, 6)
	for _, tc := range []struct {
		mean, ratio float64
		want        bool
	}{
		{3.23, .96, true}, {4.85, .9136, true}, {6, .98, false}, {4, .84, false},
	} {
		if obstructed(dark, collage.PanelLight{Samples: 1024, Mean: tc.mean, DarkRatio: tc.ratio}) != tc.want {
			t.Fatal(tc)
		}
	}
	for _, kind := range []string{"normal", "dark scene", "underexposed", "shared crop", "unavailable", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			shot, plan, im := fixedFixture(t, "abb")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var want error
			switch kind {
			case "dark scene":
				im[0], im[1], im[2] = dark, dark, dark
			case "underexposed":
				negative := -1.
				shot.Views[0].Exposure = &negative
				im[0] = dark
			case "shared crop":
				im[1] = dark
			case "unavailable":
				im[0], im[1], im[2] = nil, dark, dark
				want = ErrDollyBlack
			case "cancelled":
				im[0] = dark
				cancel()
				want = context.Canceled
			}
			original := slices.Clone(im)
			end, err := shot.recoverPanels(ctx, "", plan, im, 32, 0, func(string, []int, int64) (dollySamples, error) {
				t.Fatal("unexpected recovery", kind)
				return dollySamples{}, nil
			})
			if !errors.Is(err, want) || end != 32 || !slices.Equal(original, im) || shot.Feedback != "" {
				t.Fatal(err, want, end)
			}
		})
	}
}

func TestDollyTwoPanelReference(t *testing.T) {
	for _, tc := range []struct {
		name, order string
		rows        int
		value       uint8
		want        bool
	}{
		{"broad display", "ab", 44, 82, true},
		{"dim display", "ab", 44, 42, false},
		{"small bright sign", "ab", 30, 150, false},
		{"more than two panels", "abc", 44, 82, false},
		{"usual majority", "ab", 55, 40, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shot, plan, images := fixedFixture(t, tc.order)
			for i := range images {
				images[i] = fixedImage(0, 4)
			}
			images[1] = fixedBandImage(tc.rows, tc.value, 0)
			r := dollyReshoot{plan: plan, shot: shot, images: images}
			check, move := r.candidates()
			var want []int
			if tc.want {
				want = []int{0}
			}
			if len(move) != 0 || !slices.Equal(check, want) {
				t.Fatal(plan.PanelLight(1, images[1]), check, move)
			}
		})
	}
}

func TestDollyDarkNightSceneWithIsolatedLight(t *testing.T) {
	// As in the night-room capture, the brightest panel averages 16
	// because of a small lit area. Avoid both trial route switches.
	shot, plan, images := fixedFixture(t, "abcdefg")
	sign := fixedBandImage(24, 64, 0)
	for i := range images {
		images[i] = fixedImage(0, 4)
	}
	images[0] = sign
	if !clearPanel(plan.PanelLight(0, sign)) {
		t.Fatal("fixture did not reproduce an isolated highlight")
	}
	for pass := range 2 {
		end, err := shot.recoverPanels(t.Context(), "", plan, images, 18, pass, func(string, []int, int64) (dollySamples, error) {
			t.Fatal("night scene should not trigger a reshoot")
			return dollySamples{}, nil
		})
		if err != nil || end != 18 || shot.Feedback != "" {
			t.Fatal(end, err, shot.Feedback)
		}
	}
	// A black status header has no original to preserve. Keep the
	// opportunity to recover that sender without moving the other views.
	images[1] = nil
	clear := fixedImage(22, 32)
	end, err := shot.recoverPanels(t.Context(), "", plan, images, 18, 0, func(path string, ids []int, after int64) (dollySamples, error) {
		if path == "" || !slices.Equal(ids, []int{1}) {
			t.Fatal(path, ids)
		}
		return dollySamples{[]image.Image{clear}, []image.Image{clear}, after + 5}, nil
	})
	if err != nil || end != 23 || images[1] != clear {
		t.Fatal(end, err, images[1] == clear)
	}
}

func TestDollyDarkUpwardBlackout(t *testing.T) {
	for _, mode := range []string{"clear", "fallback", "blocked", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			shot, plan, frames := fixedFixture(t, "abcd")
			for i, angle := range []float64{-19, 341, -19} {
				shot.Views[i].Pose.Rotation.X = angle
			}
			original := slices.Clone(shot.Views)
			dark, bright := fixedImage(0, 5), fixedImage(20, 80)
			frames[0], frames[1], frames[2] = nil, nil, dark
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			read := func(path string, indices []int, after int64) (dollySamples, error) {
				calls++
				if calls == 1 {
					if path != "" || !slices.Equal(indices, []int{2}) {
						t.Fatal("recheck only the received dark panel", path, indices)
					}
					return dollySamples{[]image.Image{dark}, []image.Image{dark}, after + 1}, nil
				}
				data, err := os.ReadFile(path)
				var points []dollyPoint
				if err != nil || json.Unmarshal(data, &points) != nil || len(points) != 8 {
					t.Fatal("invalid trial", err)
				}
				check := func(i int, forward, up float64) {
					t.Helper()
					got := points[2*i].Position
					if math.Abs(got.X-float64(i)-forward) > 1e-6 || math.Abs(got.Z) > 1e-6 || got.Y != up {
						t.Fatalf("trial %d slot %d: %+v", calls, i, got)
					}
				}
				if calls == 2 {
					if !slices.Equal(indices, []int{0, 1, 2}) {
						t.Fatal(indices)
					}
					check(0, 0, .57)
					check(1, 0, .57)
					check(2, .35, .45)
					check(3, 0, 0)
					images := []image.Image{bright, bright, bright}
					if mode != "clear" {
						images[1] = nil
					}
					if mode == "cancel" {
						cancel()
					}
					return dollySamples{images, images, after + 1}, nil
				}
				if calls != 3 || !slices.Equal(indices, []int{1}) {
					t.Fatal("only the unsuccessful blackout may retry", calls, indices)
				}
				check(0, 0, 0)
				check(1, .35, .45)
				check(2, 0, 0)
				images := []image.Image{bright}
				if mode == "blocked" {
					images[0] = nil
				}
				return dollySamples{images, images, after + 1}, nil
			}
			_, err := shot.recoverPanels(ctx, "", plan, frames, 10, 0, read)
			wantCalls := 3
			var want error
			switch mode {
			case "clear":
				wantCalls = 2
			case "cancel":
				want, wantCalls = context.Canceled, 2
			case "blocked":
				want = ErrDollyBlack
			}
			if calls != wantCalls || !errors.Is(err, want) || !slices.Equal(original, shot.Views) {
				t.Fatal(calls, err, shot.Views)
			}
			if want == nil && (frames[0] != bright || frames[1] != bright || frames[2] != bright || len(shot.adjusted) != 3) {
				t.Fatal(shot.adjusted)
			}
		})
	}
}

func TestDollyDarkUpwardNearBlackCrop(t *testing.T) {
	for _, tc := range []struct {
		mean, ratio float64
		want        bool
	}{
		{.42, .995, true}, {.25, 1, true}, {1, 1, false}, {.95, .989, false}, {3.55, .951, false},
	} {
		if blackCrop(fixedImage(0, 1), collage.PanelLight{Samples: 4096, Mean: tc.mean, DarkRatio: tc.ratio}) != tc.want {
			t.Fatal(tc)
		}
	}
	for _, mode := range []string{"uniform", "black reply", "detail at start", "detail on recheck", "fallback", "retain"} {
		t.Run(mode, func(t *testing.T) {
			shot, plan, images := fixedFixture(t, "abcdee")
			shot.Views[4].Pose.Rotation.X = -19
			flat, detail, clear := fixedImage(0, 1), fixedImage(0, 5), fixedImage(35, 110)
			images[4], images[5] = flat, flat
			if mode == "detail at start" {
				images[5] = detail
			}
			calls := 0
			read := func(path string, idx []int, after int64) (dollySamples, error) {
				calls++
				if !slices.Equal(idx, []int{4, 5}) {
					t.Fatal("shared sender was split", idx)
				}
				pair := []image.Image{flat, flat}
				if calls == 1 {
					if path != "" {
						t.Fatal("original pixels require a stationary recheck")
					}
					second := slices.Clone(pair)
					if mode == "detail on recheck" {
						second[1] = detail
					}
					if mode == "black reply" {
						second[0], second[1] = nil, nil
					}
					return dollySamples{pair, second, after + 1}, nil
				}
				raw, err := os.ReadFile(path)
				var points []dollyPoint
				if err != nil || json.Unmarshal(raw, &points) != nil || len(points) != 8 {
					t.Fatal("invalid route", err)
				}
				vertical := calls == 2 && !strings.HasPrefix(mode, "detail")
				x, y := 4.35, .45
				if vertical {
					x, y = 4, .57
				}
				if p := points[0].Position; p.X != x || p.Y != y || math.Abs(p.Z) > 1e-6 {
					t.Fatalf("trial %d: got %+v, want X=%g Y=%g", calls, p, x, y)
				}
				if mode != "retain" && !(mode == "fallback" && vertical) {
					pair[0], pair[1] = clear, clear
				}
				return dollySamples{pair, pair, after + 1}, nil
			}
			end, err := shot.recoverPanels(t.Context(), "", plan, images, 42, 1, read)
			want, n := clear, 2
			if mode == "fallback" || mode == "retain" {
				n++
			}
			if mode == "retain" {
				want = flat
				if end != 42 || len(shot.retained) != 2 {
					t.Fatal("lost original frame or time", end, shot.retained)
				}
			}
			if err != nil || calls != n || images[4] != want || images[5] != want {
				t.Fatal(err, calls, shot.Feedback)
			}
		})
	}
}

func TestDollyDarkRecheck(t *testing.T) {
	dark, good, better := fixedImage(0, 6), fixedImage(52, 101), fixedImage(44, 133)
	for _, kind := range []string{"transient", "persistent", "stays dark", "one clear", "read error", "blank", "cancel", "flat", "opposite"} {
		t.Run(kind, func(t *testing.T) {
			shot, plan, im := fixedFixture(t, "aba")
			im[0], im[2] = dark, dark
			want, span, calls := dark, int64(41), 0
			if kind == "blank" {
				im[0], im[2], want = nil, nil, nil
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			read := func(path string, idx []int, after int64) (dollySamples, error) {
				calls++
				if !slices.Equal(idx, []int{0, 2}) || after != 41 {
					t.Fatal(idx, after)
				}
				a, b := dark, dark
				if kind == "cancel" {
					cancel()
					return dollySamples{}, ctx.Err()
				}
				if kind == "read error" {
					return dollySamples{}, io.ErrUnexpectedEOF
				}
				if kind == "transient" || path != "" {
					switch kind {
					case "persistent", "transient":
						a, b, want, span = good, better, better, 143
					case "one clear":
						a = good
					case "flat":
						a = fixedImage(56, 56)
						b = a
					case "blank":
						a, b = nil, nil
					case "opposite":
						a, b = good, better
					}
				}
				other := b
				if kind == "opposite" {
					other = dark
				}
				return dollySamples{[]image.Image{a, a}, []image.Image{b, other}, 143}, nil
			}
			end, err := shot.recoverPanels(ctx, "", plan, im, 41, 0, read)
			var wantErr error
			if kind == "blank" {
				wantErr = ErrDollyBlack
			}
			if kind == "cancel" {
				wantErr = context.Canceled
			}
			if !errors.Is(err, wantErr) || im[0] != want || im[2] != want || end != span || calls > 2 || calls < 1 {
				t.Fatal(err, end, calls)
			}
			if kind == "transient" && (calls != 1 || len(shot.refreshed) != 2 || len(shot.adjusted) != 0) {
				t.Fatal("transient moved the camera")
			}
		})
	}
}

func TestDollyDarkLateTrial(t *testing.T) {
	for _, mode := range []string{"caught up", "still blocked", "lost", "fresh"} {
		t.Run(mode, func(t *testing.T) {
			shot, plan, im := fixedFixture(t, "abcdefg")
			original, good := fixedImage(0, 5), fixedImage(52, 115)
			im[1], im[2] = original, original
			calls := 0
			read := func(path string, indices []int, after int64) (dollySamples, error) {
				calls++
				if calls == 3 {
					if mode == "fresh" || path != "" || after != 60 || !slices.Equal(indices, []int{2}) {
						t.Fatal("unexpected late read", path, indices, after)
					}
					if mode == "lost" {
						return dollySamples{}, io.ErrUnexpectedEOF
					}
					next := []image.Image{good}
					if mode == "still blocked" {
						next[0] = original
					}
					return dollySamples{next, next, 90}, nil
				}
				if calls > 2 || (calls == 1) != (path == "") || !slices.Equal(indices, []int{1, 2}) {
					t.Fatal("switched again or checked unaffected slots", calls, indices)
				}
				if calls == 1 {
					pair := []image.Image{original, original}
					return dollySamples{pair, pair, 40}, nil
				}
				first := []image.Image{good, fixedImage(0, 6)}
				if mode == "fresh" {
					first[1] = good
				}
				return dollySamples{first, []image.Image{good, good}, 60}, nil
			}
			end, err := shot.recoverPanels(t.Context(), "", plan, im, 32, 0, checkFastTrial(im, "", read, read))
			want, count := good, 3
			if mode == "fresh" {
				count = 2
			} else if mode != "caught up" {
				want = original
			}
			if err != nil || im[1] != good || im[2] != want || calls != count || (mode == "caught up" && end != 90) {
				t.Fatal(err, calls, end, shot.adjusted, shot.retained)
			}
		})
	}
}

func TestDollyDarkRejectsPriorSenderView(t *testing.T) {
	shot, plan, im := fixedFixture(t, "abcde")
	im[4] = nil
	_, err := shot.recoverPanels(t.Context(), "", plan, im, 45, 1, func(path string, idx []int, after int64) (dollySamples, error) {
		return dollySamples{[]image.Image{im[0]}, []image.Image{im[0]}, 46}, nil
	})
	if !errors.Is(err, ErrDollyBlack) || im[4] != nil {
		t.Fatal("stale image from another pass accepted", err)
	}
}

type fixedWriter struct{ bytes.Buffer }

func (*fixedWriter) Close() error { return nil }
func TestDollyBlackHeader(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		buf := &bytes.Buffer{}
		if err := binary.Write(buf, binary.LittleEndian, [2]int64{0, 195}); err != nil {
			t.Fatal(err)
		}
		input := &fixedWriter{}
		_, cancel := context.WithCancel(t.Context())
		s := &CollageStream{reportBlack: enabled, cancel: cancel, names: []string{"VRCSender1"}, inputs: map[string]*framePipe{
			"VRCSender1": {in: input, out: io.NopCloser(buf)},
		}}
		im, start, end, err := s.readFrames()
		cancel()
		if input.String() != "F" {
			t.Fatal(input.String())
		}
		if enabled {
			if err != nil || im[0] != nil || start != 195 || end != 195 {
				t.Fatal("black must not become a pixel buffer", im, err)
			}
		} else if !errors.Is(err, ErrDollyBlack) {
			t.Fatal("live/ordinary reader accepted a black status")
		}
	}
}

func TestDollyDarkReadSubset(t *testing.T) {
	_, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := CollageStream{names: []string{"a", "b", "c", "b"}, inputs: map[string]*framePipe{}, cancel: cancel}
	for i, name := range s.names[:3] {
		buf := &bytes.Buffer{}
		for n := range 2 {
			if err := binary.Write(buf, binary.LittleEndian, [4]uint32{1, 1, uint32(100 + i + 10*n), 0}); err != nil {
				t.Fatal(err)
			}
			buf.Write([]byte{byte(i), byte(n), 0, 255})
		}
		s.inputs[name] = &framePipe{in: &fixedWriter{}, out: io.NopCloser(buf)}
	}
	if _, _, _, err := s.readFrames("a", "missing"); err == nil {
		t.Fatal("missing input accepted")
	}
	got, err := readDollySamples(&s, []string{"c", "b", "c"}, 99)
	if err != nil || got.end != 112 || len(got.second) != 3 ||
		got.first[0] != got.first[2] || got.second[0] != got.second[2] ||
		got.first[0] == got.second[0] || got.second[1].At(0, 0) != (color.RGBA{1, 1, 0, 255}) {
		t.Fatal("did not preserve frame identity, order and time", err, got.end)
	}
	for name, want := range map[string]string{"a": "", "b": "FF", "c": "FF"} {
		if sent := s.inputs[name].in.(*fixedWriter).String(); sent != want {
			t.Fatal(name, sent)
		}
	}
}

func TestDollyWarmReadDisconnect(t *testing.T) {
	bad, fresh := fixedImage(1, 4), fixedImage(36, 120)
	n := 0
	pipe := namedPass(func(names ...string) ([]image.Image, int64, int64, error) {
		n++
		if n == 1 {
			return []image.Image{bad}, 17, 20, nil
		}
		return nil, 0, 0, io.ErrClosedPipe
	})
	recovered := 0
	reconnect := func(path string, ids []int, after int64) (dollySamples, error) {
		recovered++
		if path != "" || after != 20 || !slices.Equal(ids, []int{2}) {
			t.Fatal("switched or reused a partial read", path, ids, after)
		}
		return dollySamples{[]image.Image{fresh}, []image.Image{fresh}, 30}, nil
	}
	s, err := readWarmDolly(pipe, []string{"VRCSender3"}, []int{2}, 13, "", reconnect)
	if err != nil || recovered != 1 || n != 2 || s.first[0] != fresh || s.second[0] != fresh || s.end != 30 {
		t.Fatal("recovery", err, n, recovered)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	shot := &DollyShot{}
	read := shot.samplePanels(ctx, Config{}, collage.Layout{}, true, nil)
	if _, err = readWarmDolly(pipe, []string{"VRCSender3"}, []int{2}, 13, "", read); !errors.Is(err, context.Canceled) {
		t.Fatal("reconnected after cancellation", err)
	}
}
