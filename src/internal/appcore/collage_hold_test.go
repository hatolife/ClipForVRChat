package appcore

import (
	"context"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

func TestDollyHoldMainMapping(t *testing.T) {
	for _, tc := range []struct{ ids, second, senders string }{
		{"abcde", "aecd", "12342"},
		{"abcdef", "aefd", "123423"},
		{"abcdefg", "aefg", "1234234"},
		{"aabbcde", "aecd", "1122342"},
		{"abcdeef", "aefd", "1234223"},
		{"abcdeae", "aecd", "1234212"},
	} {
		t.Run(tc.ids, func(t *testing.T) {
			shot, l, _ := fixedLayout(t, tc.ids)
			var sources []SpoutSenderInfo
			for i := 1; i <= 4; i++ {
				sources = append(sources, SpoutSenderInfo{Name: fmt.Sprintf("VRC Sender %d", i)})
			}
			original := shot.Plan
			if !AssignDollyInputs(l, sources) || original.Validate(l) != nil {
				t.Fatal("original inputs")
			}
			base := slices.Clone(l.Panels)
			p := original.WithPreview(nil)
			p.pinMain(l)
			if p.Validate(l) != nil || strings.Join(p.Second, "") != tc.second || original.Validate(collage.Layout{Panels: base}) != nil || original.Second[0] != "e" {
				t.Fatal("incorrect route or mutated prepared mapping", p.Second, original.Second)
			}
			next := p.secondLayout(l)
			for i, n := range tc.senders {
				want := sources[n-'1'].Name
				if l.Panels[i].Sender != want {
					t.Fatal(i, l.Panels[i].Sender, want)
				}
				if p.slots[i] < 4 {
					want = sources[1].Name
				}
				if next.Panels[i].Sender != want {
					t.Fatal("unexpected secondary input", i, next.Panels[i].Sender)
				}
			}
			before, after := 1.0, 2.0
			shot.Plan = p
			shot.Views[0].Zoom = &before
			shot.Views[4].Zoom = &after
			if z := shot.zoomChange(); z.read != nil || z.unconfirmed {
				t.Fatal("secondary view requested a main zoom wait")
			}
		})
	}
}

func TestDollyHoldMainSwitch(t *testing.T) {
	for _, tc := range []struct {
		ids, second           string
		spare, dark, separate bool
	}{
		{"abcde", "aecd", true, true, false},
		{"abcdef", "aefd", true, true, false},
		{"abcdefg", "aefg", true, false, false},
		{"abcdefg", "efgd", true, true, false},
		{"abcdefg", "aefg", false, false, true},
		{"aabcdee", "aecd", false, false, false},
	} {
		t.Run(tc.ids+"-"+tc.second, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				shot, l, frames := fixedLayout(t, tc.ids)
				p := shot.Plan
				p.fastTemporary = true
				p.SeparateInputs = tc.separate
				for i, slot := range p.slots {
					l.Panels[i].Sender = fmt.Sprintf("VRCSender%d", slot%4+1)
				}
				if tc.spare {
					p.spare = &dollySpare{layout: l}
					defer p.spare.close()
				}
				corrected := fixedImage(100, 200)
				p.check = func(plan *collage.Plan, images []image.Image, end int64, pass int, active passInput) (int64, error) {
					if pass == 0 && tc.dark {
						images[2] = fixedImage(0, 4)
						r := dollyReshoot{shot: shot, plan: plan, images: images, end: end, spare: p.spare}
						if !p.spare.prepare(&r, shot.Views, []int{2}) {
							t.Fatal("missing parallel correction")
						}
						if slices.Contains(p.slots, 4+p.slots[p.spare.previous]) {
							t.Fatal("correction replaced a new view")
						}
					}
					return end, nil
				}
				firstReads, opens, probes, kept := 0, 0, 0, 0
				open := func(layout collage.Layout) (passInput, error) {
					opens++
					if opens == 1 {
						return namedPass(func(names ...string) ([]image.Image, int64, int64, error) {
							if len(names) == 0 {
								firstReads++
								return frames, 10, 15, nil
							}
							probes++
							if len(names) != 1 || names[0] != l.Panels[p.spare.previous].Sender {
								t.Errorf("wrong spare: %v", names)
							}
							at := int64(300 + probes)
							return []image.Image{corrected}, at, at, nil
						}), nil
					}
					if p.Validate(l) != nil || strings.Join(p.Second, "") != tc.second {
						return nil, fmt.Errorf("invalid second pass %v", p.Second)
					}
					return mockPass(func() ([]image.Image, int64, int64, error) {
						var extra []image.Image
						for _, panel := range layout.Panels {
							sender := panel.Sender[len(panel.Sender)-1] - '1'
							id := p.Second[sender]
							shade := uint8(id[0]-'a') * 30
							extra = append(extra, fixedImage(shade, shade+24))
						}
						return extra, 250, 260, nil
					}), nil
				}
				p.keep = func(images []image.Image) {
					kept++
					if tc.dark && images[2] != corrected {
						t.Fatal("uncorrected preview")
					}
					for i, slot := range p.slots {
						if slot < 4 {
							continue
						}
						r, _, _, _ := images[i].At(0, 0).RGBA()
						if uint8(r>>8) != (p.ids[i][0]-'a')*30 {
							t.Fatal("wrong preview input", i)
						}
					}
				}
				img, span, err := p.capture(t.Context(), l, open, func() error { return nil }, func(reason string) error { t.Fatal("unexpected retry", reason); return nil })
				want := int64(250)
				if tc.dark {
					want = 292
				}
				if err != nil || img == nil || span != want || firstReads != 1 || opens != 2 || kept != 1 || tc.dark != (probes == 2) {
					t.Fatal(err, span, firstReads, opens, kept, probes)
				}
			})
		})
	}
}

func TestDollyHoldMainStaleSender(t *testing.T) {
	shot, l, frames := fixedLayout(t, "aabcdef")
	p := shot.Plan
	for i, slot := range p.slots {
		l.Panels[i].Sender = fmt.Sprintf("VRCSender%d", slot%4+1)
	}
	p.pinMain(l)
	frames[0] = fixedImage(150, 190)
	frames[1] = frames[0]
	extra := slices.Clone(frames)
	extra[5], extra[6] = frames[2], frames[0]
	if reason := p.retryReason(frames, extra, 120, 179); reason != "unchanged_sender_2" {
		t.Fatal("missed stale sender", reason)
	}
	extra[5] = frames[0]
	if reason := p.retryReason(frames, extra, 120, 179); reason != "" {
		t.Fatal("compared against the wrong sender", reason)
	}
	r := &dollyReshoot{shot: shot, images: frames}
	if (&dollySpare{}).prepare(r, shot.Views, []int{0}) {
		t.Fatal("moved the main view to a spare")
	}
	shot, l, frames = fixedLayout(t, "abcdefg")
	shot.Plan.pinMain(l)
	r = &dollyReshoot{shot: shot, images: frames}
	if (&dollySpare{}).prepare(r, shot.Views, []int{2}) {
		t.Fatal("overwrote the seventh view")
	}
}

func TestDollyHoldMainLateOpenError(t *testing.T) {
	for _, startupFails := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			shot, l, frames := fixedLayout(t, "abcdefg")
			p := shot.Plan
			p.fastTemporary = true
			p.spare = &dollySpare{}
			for i, slot := range p.slots {
				l.Panels[i].Sender = fmt.Sprintf("VRCSender%d", slot%4+1)
			}
			changed := make(chan struct{})
			first := &trackedPass{mockPass: func() ([]image.Image, int64, int64, error) { return frames, 10, 12, nil }}
			second := &trackedPass{mockPass: func() ([]image.Image, int64, int64, error) {
				t.Error("read after failed switch")
				return frames, 14, 18, nil
			}}
			opened := false
			startupErr, switchErr := errors.New("start"), errors.New("switch")
			open := func(layout collage.Layout) (passInput, error) {
				if !opened {
					opened = true
					return first, nil
				}
				<-changed
				if startupFails {
					return nil, startupErr
				}
				return second, nil
			}
			img, _, err := p.capture(t.Context(), l, open, func() error { close(changed); return switchErr }, nil)
			if img != nil || !errors.Is(err, switchErr) || errors.Is(err, startupErr) != startupFails || first.closes != 1 || (!startupFails && second.closes != 1) {
				t.Fatal("did not join receiver startup", err, first.closes, second.closes)
			}
		})
	}
}

func TestDollyHoldMainColdStart(t *testing.T) {
	for _, mode := range []string{"ready", "warm", "warm still slow", "stale", "backwards", "lost", "canceled", "moved", "black", "prepared"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				shot, _, frames := fixedLayout(t, "abcdef")
				p := shot.Plan
				p.fastTemporary = mode != "prepared"
				calls := 0
				p.mainMoved = func() bool { return calls == 2 && mode == "moved" }
				fresh := slices.Clone(frames)
				fresh[0] = fixedImage(98, 170)
				lost := errors.New("lost")
				first := mockPass(func() ([]image.Image, int64, int64, error) {
					calls++
					if calls == 1 {
						switch mode {
						case "ready":
							return frames, 100, 200, nil
						case "black":
							frames[1] = nil
						case "canceled":
							cancel()
						}
						return frames, 100, 456, nil
					}
					if calls > 2 {
						t.Fatal("repeated warmup")
					}
					switch mode {
					case "warm still slow":
						return fresh, 509, 720, nil
					case "stale":
						return fresh, 456, 461, nil
					case "backwards":
						return fresh, 460, 459, nil
					case "lost":
						return nil, 0, 0, lost
					}
					return fresh, 463, 465, nil
				})
				got, begin, end, err := p.readFirst(ctx, first)
				wantErr := map[string]error{"stale": ErrDollyUnchanged, "backwards": ErrDollyUnchanged, "lost": lost, "canceled": context.Canceled, "moved": ErrDollyMoved}[mode]
				if !errors.Is(err, wantErr) {
					t.Fatal(mode, err)
				}
				switch mode {
				case "warm", "warm still slow":
					if calls != 2 || got[0] != fresh[0] || begin <= 456 || end < begin {
						t.Fatal("wrong sample", calls, begin, end)
					}
				case "ready", "black", "prepared":
					if calls != 1 || got[0] != frames[0] || begin != 100 {
						t.Fatal("additional request", calls, begin, end)
					}
				default:
					if got != nil || (mode == "canceled" && calls != 1) {
						t.Fatal("unexpected result", calls)
					}
				}
			})
		})
	}
}
