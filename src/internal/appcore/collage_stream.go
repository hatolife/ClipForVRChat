package appcore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/hatolife/ClipForVRChat/internal/collage"
)

type framePipe struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out io.ReadCloser
}

var ErrDollyBlack = errors.New("Spoutの黒い映像が続いています。カメラの前の遮蔽物と露出を確認してください")

// ErrCollagePartial distinguishes an interrupted group from a complete
// outage. The incomplete frames must never be rendered, saved or posted.
var ErrCollagePartial = errors.New("一部の映像だけを受信しました")

func startPipe(ctx context.Context, helper, mode string, reportBlack bool) (*framePipe, error) {
	cmd := exec.CommandContext(ctx, helper, mode)
	if reportBlack {
		// Old standalone helpers still receive the same --collage-in and F.
		// This option is local to a fixed shot, never the parent or live output.
		cmd.Env = append(cmd.Environ(), "CLIPFORVRCHAT_DOLLY_REPORT_BLACK=1")
	}
	hideSpoutHelperWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	return &framePipe{cmd, in, out}, nil
}

func (p *framePipe) read() (*image.RGBA, int64, error) {
	if _, err := p.in.Write([]byte{'F'}); err != nil {
		return nil, 0, err
	}
	var h struct {
		Width, Height uint32
		Time          int64
	}
	if err := binary.Read(p.out, binary.LittleEndian, &h); err != nil {
		return nil, 0, err
	}
	if h.Width == 0 && h.Height == 0 && h.Time > 0 {
		return nil, h.Time, ErrDollyBlack
	}
	if h.Width == 0 || h.Height == 0 || h.Width > 16384 || h.Height > 16384 || h.Width*h.Height > 16*1024*1024 {
		return nil, 0, fmt.Errorf("Spout画像サイズが不正です")
	}
	img := image.NewRGBA(image.Rect(0, 0, int(h.Width), int(h.Height)))
	_, err := io.ReadFull(p.out, img.Pix)
	return img, h.Time, err
}

func (p *framePipe) send(img *image.RGBA) error {
	size := [2]uint32{uint32(img.Rect.Dx()), uint32(img.Rect.Dy())}
	if err := binary.Write(p.in, binary.LittleEndian, size); err != nil {
		return err
	}
	if _, err := p.in.Write(img.Pix); err != nil {
		return err
	}
	var ack [1]byte
	if _, err := io.ReadFull(p.out, ack[:]); err != nil || ack[0] != 'K' {
		return fmt.Errorf("Spout出力に失敗しました")
	}
	return nil
}

// CollageStream has one caller at a time. Cancellation also unblocks stalled pipes.
type CollageStream struct {
	reportBlack bool // Only Clip-controlled fixed routes can retry a missing image.
	plan        *collage.Plan
	names       []string
	inputs      map[string]*framePipe
	output      *framePipe
	cancel      context.CancelFunc
}

func NewCollageStream(parent context.Context, cfg AutoCaptureStreamConfig, l collage.Layout, live bool) (*CollageStream, error) {
	plan, err := l.Compile()
	if err != nil {
		return nil, err
	}
	return openCollagePipes(parent, cfg, l, plan, live, false)
}

// Raw passes share a single render plan and only need their input pipes.
func openCollagePipes(parent context.Context, cfg AutoCaptureStreamConfig, l collage.Layout, plan *collage.Plan, live, reportBlack bool) (*CollageStream, error) {
	names := make([]string, len(l.Panels))
	unique := map[string]bool{}
	for i, p := range l.Panels {
		n := p.Sender
		if strings.TrimSpace(n) == "" || strings.ContainsAny(n, "\x00\r\n") || strings.HasPrefix(strings.ToLower(n), "clipforvrchat collage") {
			return nil, fmt.Errorf("枠 %d の入力を指定してください", i+1)
		}
		names[i] = n
		unique[n] = true
	}
	helper, err := ResolveSpoutHelperPath(cfg.SpoutHelperPath)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	s := &CollageStream{plan: plan, names: names, inputs: map[string]*framePipe{}, cancel: cancel, reportBlack: reportBlack}
	for n := range unique {
		p, e := startPipe(ctx, helper, "--collage-in", reportBlack)
		if e != nil {
			s.Close()
			return nil, e
		}
		s.inputs[n] = p
		if _, e = io.WriteString(p.in, n+"\n"); e != nil {
			s.Close()
			return nil, e
		}
	}
	if live {
		s.output, err = startPipe(ctx, helper, "--collage-out", false)
		if err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *CollageStream) Close() {
	// EOF gives the helper a chance to unregister its sender before forced termination.
	timeout := time.AfterFunc(time.Second, s.cancel)
	defer timeout.Stop()
	defer s.cancel()
	if s.output != nil {
		s.output.in.Close()
	}
	for _, p := range s.inputs {
		p.in.Close()
	}
	if s.output != nil {
		_ = s.output.cmd.Wait()
	}
	for _, p := range s.inputs {
		_ = p.cmd.Wait()
	}
}

// With no selection, return the whole layout. A correction can request just
// its senders, in panel order. Repeated panels share one fresh read.
func (s *CollageStream) readFrames(names ...string) ([]image.Image, int64, int64, error) {
	if len(names) == 0 {
		names = s.names
	}
	for _, name := range names {
		if s.inputs[name] == nil {
			return nil, 0, 0, fmt.Errorf("%s の受信が開始されていません", name)
		}
	}
	const limit = 6 * time.Second
	timeout := time.AfterFunc(limit, s.cancel)
	type frame struct {
		img *image.RGBA
		at  int64
		err error
	}
	frames := map[string]*frame{}
	var wg sync.WaitGroup
	for _, name := range names {
		if frames[name] != nil {
			continue
		}
		p := s.inputs[name]
		f := &frame{}
		frames[name] = f
		wg.Go(func() { f.img, f.at, f.err = p.read() })
	}
	wg.Wait()
	// A blocked helper killed by the watchdog also closes stdout. Report
	// the deadline separately from an immediate EOF or a missing sender.
	expired := !timeout.Stop()
	var first, last int64
	images := make([]image.Image, len(names))
	for i, name := range names {
		f := frames[name]
		if f.err != nil && !(s.reportBlack && errors.Is(f.err, ErrDollyBlack)) {
			detail := ""
			if expired {
				detail = fmt.Sprintf("（受信待ちが%d秒でタイムアウト）", int(limit/time.Second))
			}
			err := fmt.Errorf("%s の新しいフレームを受信できません%s: %w", name, detail, f.err)
			// All readers have finished. A later panel may be the only
			// one that worked. A truncated frame also has a non-nil img.
			for _, other := range frames {
				if other.err == nil && other.img != nil {
					err = fmt.Errorf("%w。%w", ErrCollagePartial, err)
					break
				}
			}
			return nil, 0, 0, err
		}
		if i == 0 || first > f.at {
			first = f.at
		}
		if last < f.at {
			last = f.at
		}
		if f.img != nil {
			images[i] = f.img
		}
	}
	return images, first, last, nil
}

func (s *CollageStream) Frame() (*image.RGBA, int64, error) {
	return s.FrameWithPreview(nil)
}
func (s *CollageStream) FrameWithPreview(keep func([]image.Image)) (*image.RGBA, int64, error) {
	images, first, last, err := s.readFrames()
	if err != nil {
		return nil, 0, err
	}
	return s.render(images, last-first, keep)
}

func (s *CollageStream) render(images []image.Image, span int64, keep func([]image.Image)) (*image.RGBA, int64, error) {
	img, err := s.plan.Render(images)
	if err == nil && keep != nil {
		keep(images)
	}
	if err == nil && s.output != nil {
		err = s.output.send(img)
	}
	return img, span, err
}
