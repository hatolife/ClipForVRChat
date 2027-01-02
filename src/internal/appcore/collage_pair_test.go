package appcore

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"io"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

type mockPass func() ([]image.Image, int64, int64, error)

func (f mockPass) readFrames(...string) ([]image.Image, int64, int64, error) { return f() }
func (mockPass) Close()                                                      {}

func TestDollyReadDeadline(t *testing.T) {
	for _, stalled := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			r, w := io.Pipe()
			defer r.Close()
			if !stalled {
				w.Close()
			}
			s := CollageStream{
				cancel: func() { w.Close() },
				names:  []string{"VRCSender3"},
				inputs: map[string]*framePipe{"VRCSender3": {in: &fixedWriter{}, out: r}},
			}
			img, _, _, err := s.readFrames()
			if img != nil || !errors.Is(err, io.EOF) || !strings.Contains(err.Error(), "VRCSender3") ||
				strings.Contains(err.Error(), "タイムアウト") != stalled {
				t.Fatal(stalled, img, err)
			}
		})
	}
}

func TestDollyPartialRead(t *testing.T) {
	full := []byte{1, 0, 0, 0, 1, 0, 0, 0, 33, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3, 255}
	for _, tc := range []struct {
		name    string
		a, b    []byte
		partial bool
	}{
		{"first missing", nil, full, true},
		{"second missing", full, nil, true},
		{"one truncated", full, full[:19], true},
		{"both missing", nil, nil, false},
		{"only a truncated frame", nil, full[:19], false},
		{"one black report", nil, []byte{0, 0, 0, 0, 0, 0, 0, 0, 33, 0, 0, 0, 0, 0, 0, 0}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := CollageStream{reportBlack: true, cancel: func() {}, names: []string{"a", "b", "a"}, inputs: map[string]*framePipe{
				"a": {in: &fixedWriter{}, out: io.NopCloser(bytes.NewReader(tc.a))},
				"b": {in: &fixedWriter{}, out: io.NopCloser(bytes.NewReader(tc.b))},
			}}
			images, begin, end, err := s.readFrames()
			if images != nil || begin != 0 || end != 0 || err == nil || errors.Is(err, ErrCollagePartial) != tc.partial {
				t.Fatal("unexpected partial input", images, begin, end, err)
			}
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatal("original pipe error lost", err)
			}
		})
	}
}

func TestDollySeparateInputs(t *testing.T) {
	for _, mode := range []string{"success", "open failed", "stale", "read failed"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				shot, l, frames := fixedLayout(t, "abcdefg")
				p := shot.Plan
				p.SeparateInputs = true
				for i, slot := range p.slots {
					l.Panels[i].Sender = "VRCSender" + string(rune('1'+slot%4))
				}
				var opened []*trackedPass
				var checked, changed, published int
				lost := errors.New("lost")
				open := func(_ collage.Layout) (passInput, error) {
					index := len(opened)
					if index > 0 && (opened[index-1].closes != 1 || checked != 1) {
						t.Fatal("overlapping receiver groups or unfinished correction")
					}
					if index == 1 && mode == "open failed" {
						return (*trackedPass)(nil), lost
					}
					pass := &trackedPass{}
					opened = append(opened, pass)
					pass.mockPass = func() ([]image.Image, int64, int64, error) {
						if pass.closes != 0 || changed != index {
							t.Fatal("reading a closed receiver or the wrong route")
						}
						if index == 0 {
							return frames, 100, 160, nil
						}
						if mode == "read failed" {
							return nil, 0, 0, lost
						}
						extra := make([]image.Image, len(frames))
						for i := range extra {
							extra[i] = fixedImage(100, 210)
						}
						if mode == "stale" && index == 1 {
							extra[5] = frames[1]
						}
						at := int64(100 + 400*index)
						return extra, at, at + 20, nil
					}
					return pass, nil
				}
				p.check = func(_ *collage.Plan, _ []image.Image, end int64, pass int, active passInput) (int64, error) {
					if pass != checked || active != opened[len(opened)-1] || opened[len(opened)-1].closes != 0 {
						t.Fatal("wrong active receiver for correction")
					}
					checked++
					return end + 12, nil
				}
				p.keep = func([]image.Image) { published++ }
				img, span, err := p.capture(t.Context(), l, open, func() error { changed++; return nil }, func(reason string) error {
					if reason != "unchanged_sender_2" || changed != 1 {
						t.Fatal("unexpected retry", reason)
					}
					changed++
					return nil
				})
				for _, pass := range opened {
					if pass.closes != 1 {
						t.Fatal("unexpected close count", pass.closes)
					}
				}
				if strings.HasSuffix(mode, "failed") {
					if !errors.Is(err, lost) || img != nil || published != 0 {
						t.Fatal("published partial shot", err)
					}
				} else if err != nil || img == nil || published != 1 || checked != 2 || span != int64(400*changed+32) {
					t.Fatal(err, published, checked, span)
				}
			})
		})
	}
}

func TestCollageDollyPair(t *testing.T) {
	if PlanDollyPair([]string{"a", "b", "c", "d", "d", "a"}) != nil {
		t.Fatal("shared views should use a single pass")
	}
	for _, tc := range []struct{ ids, second string }{{"abcdefg", "efgd"}, {"abcdeaf", "efcd"}, {"aabbcde", "ebcd"}, {"abcdeee", "ebcd"}} {
		t.Run(tc.ids, func(t *testing.T) {
			ids := strings.Split(tc.ids, "")
			pair := PlanDollyPair(ids)
			if strings.Join(pair.First, "") != "abcd" || strings.Join(pair.Second, "") != tc.second {
				t.Fatal(pair)
			}
			l := collage.Layout{Width: 700, Height: 100}
			path := ""
			for i, id := range ids {
				leaf := path
				if i < 6 {
					l.Cuts = append(l.Cuts, collage.Cut{Path: path, Position: 1 / float64(7-i), Color: "#ffffff"})
					leaf += "0"
					path += "1"
				}
				name := "VRCSender" + string('1'+(id[0]-'a')%4)
				l.Panels = append(l.Panels, collage.Panel{Path: leaf, Zoom: 1, View: id, Sender: name})
			}
			reads := 0
			var lost error
			open := func(layout collage.Layout) (passInput, error) {
				return mockPass(func() ([]image.Image, int64, int64, error) {
					if reads == 1 && lost != nil {
						return nil, 0, 0, lost
					}
					reads++
					senders := map[string]bool{}
					var images []image.Image
					for _, p := range layout.Panels {
						senders[p.Sender] = true
						n := int(p.Sender[len(p.Sender)-1]-'1') + 4*(reads-1)
						tile := image.NewRGBA(image.Rect(0, 0, 1, 1))
						tile.SetRGBA(0, 0, color.RGBA{uint8(n * 30), 0, 0, 255})
						images = append(images, tile)
					}
					if (reads == 1 && len(senders) != 4) || (reads == 2 && len(senders) != strings.IndexAny(tc.second, "bcd")) {
						t.Fatal(senders)
					}
					return images, int64(reads * 1200), int64(reads*1200 + 45), nil
				}), nil
			}
			changes := 0
			img, ms, err := pair.capture(t.Context(), l, open, func() error { changes++; return nil }, nil)
			if err != nil || reads != 2 || changes != 1 || ms != 1245 {
				t.Fatal(err, reads, changes, ms)
			}
			for i, id := range ids {
				if got := img.RGBAAt(i*100+50, 50).R; got != (id[0]-'a')*30 {
					t.Fatal(i, id, got)
				}
			}
			reads = 0
			lost = errors.New("sender lost")
			out, _, err := pair.capture(t.Context(), l, open, func() error { return nil }, nil)
			if out != nil || !errors.Is(err, lost) {
				t.Fatal("partial output", err)
			}
			l.Panels[0].Sender = "VRCSender2"
			if pair.Validate(l) == nil {
				t.Fatal("stale sender accepted")
			}
		})
	}
}

func TestCollageAssignTemporary(t *testing.T) {
	l := collage.Layout{}
	for _, id := range []string{"a", "b", "a", "c", "d", "e", "f"} {
		l.Panels = append(l.Panels, collage.Panel{View: id})
	}
	sources := []SpoutSenderInfo{{Name: "VRCSender3"}, {Name: "VRC Sender 1"}, {Name: "OBS"}, {Name: "VRCSender2"}, {Name: "VRCSender4"}}
	if AssignDollyInputs(l, sources[:4]) || !AssignDollyInputs(l, sources) {
		t.Fatal("missing or complete inputs")
	}
	if l.Panels[5].Sender != "VRC Sender 1" || l.Panels[6].Sender != "VRCSender2" {
		t.Fatal(l.Panels)
	}
	if AssignDollyInputs(l, append(sources, SpoutSenderInfo{Name: "VRCSender1"})) {
		t.Fatal("ambiguous inputs")
	}
}
