package appcore

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func TestDollySparePath(t *testing.T) {
	for _, tc := range []struct {
		order, want string
		panel, slot int
	}{
		{"abcde", "ebcd", 1, 1},
		{"abcdef", "efcb", 1, 3},
		{"abcdefg", "efgc", 2, 3},
		{"abcdeaf", "efcd", 3, 3},
		{"aabbcde", "ebcd", 2, 1},
	} {
		t.Run(tc.order, func(t *testing.T) {
			shot, plan, images := fixedFixture(t, tc.order)
			p := shot.Plan
			second := slices.Clone(p.Second)
			spare := &dollySpare{}
			r := dollyReshoot{shot: shot, plan: plan, images: images, spare: spare}
			var indices []int
			for i, id := range p.ids {
				if id == p.ids[tc.panel] {
					indices = append(indices, i)
					images[i] = fixedImage(0, 4)
				}
			}
			r.tryPosition(indices, true)
			if !spare.pending() || p.slots[spare.previous] != tc.slot || !slices.Equal(p.Second, second) {
				t.Fatal("wrong sender or mutated plan", p.Second)
			}
			raw, err := os.ReadFile(spare.path)
			var points []dollyPoint
			if err != nil || json.Unmarshal(raw, &points) != nil || len(points) != 8 {
				t.Fatal("invalid route", err)
			}
			for i, id := range strings.Split(tc.want, "") {
				want := shot.Views[p.slots[slices.Index(p.ids, id)]].Pose.Position
				if i == tc.slot {
					want.X += .35
					want.Y += .45
				}
				a := points[2*i]
				if a != points[2*i+1] || a.PathIndex != i || a.Position.X != want.X || a.Position.Y != want.Y {
					t.Fatal(i, a, want)
				}
			}
			name := spare.path
			spare.close()
			if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) || spare.pending() {
				t.Fatal("trial not cleaned up", err)
			}
		})
	}
}

func TestDollySpareIndependentTrials(t *testing.T) {
	shot, plan, im := fixedFixture(t, "abcdefg")
	r := dollyReshoot{shot: shot, plan: plan, images: im, black: map[string]bool{"b": true}}
	s := &dollySpare{}
	if s.prepare(&r, shot.Views, []int{0}) || s.prepare(&r, shot.Views, []int{1}) || s.prepare(&r, shot.Views, []int{2, 3}) {
		t.Fatal("main, vertical or multiple views must keep independent trial")
	}
	im[2] = nil
	if s.prepare(&r, shot.Views, []int{2}) {
		t.Fatal("lost original cannot be deferred")
	}
}

type namedPass func(...string) ([]image.Image, int64, int64, error)

func (f namedPass) readFrames(names ...string) ([]image.Image, int64, int64, error) {
	return f(names...)
}
func (namedPass) Close() {}

func TestDollySpareSamples(t *testing.T) {
	for _, mode := range []string{"success", "old camera", "dark second", "black", "stale", "time reversed", "lost"} {
		t.Run(mode, func(t *testing.T) {
			shot, plan, im := fixedFixture(t, "abbcdef")
			dark, bright := fixedImage(0, 4), fixedImage(80, 120)
			im[1], im[2] = dark, dark
			r := dollyReshoot{shot: shot, plan: plan, images: im}
			s := &dollySpare{}
			for _, slot := range shot.Plan.slots {
				s.layout.Panels = append(s.layout.Panels, collage.Panel{Sender: fmt.Sprintf("VRCSender%d", slot%4+1)})
			}
			if !s.prepare(&r, shot.Views, []int{1, 2}) {
				t.Fatal("expected a combined trial")
			}
			defer s.close()
			calls := 0
			first := namedPass(func(names ...string) ([]image.Image, int64, int64, error) {
				calls++
				if !slices.Equal(names, []string{"VRCSender4"}) {
					t.Error("not an idle input", names)
				}
				view, at := bright, int64(calls+30)
				switch {
				case mode == "old camera" && calls == 1:
					view = im[4]
				case mode == "dark second" && calls == 2:
					view = dark
				case mode == "black":
					view = nil
				case mode == "stale" && calls == 1:
					at = 30
				case mode == "time reversed" && calls == 2:
					at = 29
				case mode == "lost":
					return nil, 0, 0, io.ErrUnexpectedEOF
				}
				return []image.Image{view}, at, at, nil
			})
			second := mockPass(func() ([]image.Image, int64, int64, error) {
				return im, 31, 31, nil
			})
			_, _, end, err := s.readSecond(first, second, 30)
			if err != nil || end != 31 || s.accept() != (mode == "success") {
				t.Fatal("unexpected result", err, end, s.err)
			}
			if mode == "success" {
				if calls != 2 || s.samples.end != 32 || im[1] != bright || im[2] != bright || !slices.Equal(shot.adjusted, []int{1, 2}) {
					t.Fatal("lost a repeated panel or timestamp")
				}
			} else if im[1] != dark || im[2] != dark || len(shot.adjusted) != 0 {
				t.Fatal("partial result was kept")
			}
		})
	}
}

func TestDollySpareReplay(t *testing.T) {
	for _, mode := range []string{"success", "displaced", "failed twice", "held spare", "lost second"} {
		t.Run(mode, func(t *testing.T) {
			shot, l, im := fixedLayout(t, "abcdefg")
			p := shot.Plan
			for i, slot := range p.slots {
				l.Panels[i].Sender = fmt.Sprintf("VRCSender%d", slot%4+1)
			}
			dark := fixedImage(0, 4)
			im[2] = dark
			initial, replay := fixedImage(90, 170), fixedImage(120, 196)
			secondary := fixedImage(12, 48)
			opens, retries, probes, published := 0, 0, 0, 0
			s := &dollySpare{layout: l}
			p.spare = s
			defer s.close()
			s.fallback = func(path string, indices []int, after int64) (dollySamples, error) {
				if mode != "held spare" || path == "" || !slices.Equal(indices, []int{2}) || after != 162 {
					t.Fatal("unexpected split", mode, indices, after)
				}
				return dollySamples{[]image.Image{replay}, []image.Image{replay}, 178}, nil
			}
			p.check = func(plan *collage.Plan, images []image.Image, end int64, pass int, active passInput) (int64, error) {
				if pass == 0 {
					r := dollyReshoot{shot: shot, plan: plan, images: images, end: end, spare: s}
					r.tryPosition([]int{2}, true)
				}
				return end, nil
			}
			p.keep = func(images []image.Image) {
				published++
				if images[4] != secondary || (retries > 0 && images[2] != replay) || (retries == 0 && images[2] != initial) {
					t.Fatal("stale preview")
				}
			}
			open := func(layout collage.Layout) (passInput, error) {
				opens++
				if opens == 1 {
					return namedPass(func(names ...string) ([]image.Image, int64, int64, error) {
						if len(names) == 0 {
							return im, 10, 23, nil
						}
						probes++
						at := int64(160 + probes + 100*retries)
						view := initial
						if mode == "held spare" {
							view = im[3]
						} else if retries > 0 {
							view = replay
						}
						return []image.Image{view}, at, at, nil
					}), nil
				}
				return mockPass(func() ([]image.Image, int64, int64, error) {
					if mode == "lost second" {
						return nil, 0, 0, io.ErrUnexpectedEOF
					}
					frames := make([]image.Image, len(im))
					for i := range frames {
						frames[i] = secondary
					}
					at := int64(145 + retries*100)
					return frames, at, at + 2, nil
				}), nil
			}
			change := func() error {
				p.mainMoved = func() bool { return mode == "failed twice" || (mode == "displaced" && retries == 0) }
				return nil
			}
			img, span, err := p.capture(t.Context(), l, open, change, func(reason string) error {
				retries++
				if len(shot.adjusted) != 0 && mode != "held spare" {
					t.Fatal("accepted unverified correction")
				}
				if (mode == "held spare") != (reason == "unconfirmed_correction") {
					t.Fatal(mode, reason)
				}
				return nil
			})
			switch mode {
			case "lost second", "failed twice":
				want := error(io.ErrUnexpectedEOF)
				if mode == "failed twice" {
					want = ErrDollyMoved
				}
				if !errors.Is(err, want) || published != 0 || img != nil || len(shot.adjusted) != 0 {
					t.Fatal("partial result", err)
				}
			default:
				want := map[string]int64{"success": 152, "displaced": 254, "held spare": 237}[mode]
				if err != nil || span != want || published != 1 || opens != 2+retries || !slices.Equal(shot.adjusted, []int{2}) {
					t.Fatal(mode, span, err, opens, retries, published, shot.adjusted)
				}
			}
		})
	}
}
