// Package inference manages the frame preprocessing pipeline and coordinates
// YOLO inference with frame-dropping when the detector is busy.
package inference

import (
	"fmt"
	"image"
	"image/color"
	"sync"
	"sync/atomic"
	"time"

	"github.com/itssimmons/ai-live-scan/runtime/internal/yolo"
)

// ResultCallback is called with detection results after each successful inference.
type ResultCallback func(detections []yolo.Detection, inferenceTime time.Duration)

// Engine manages the preprocessing and inference pipeline.
type Engine struct {
	detector *yolo.Detector
	callback ResultCallback
	frameCh  chan *image.NRGBA // capacity 1; new frames replace old ones
	stopCh   chan struct{}
	stopped  atomic.Bool
	wg       sync.WaitGroup
	logger   func(format string, args ...any)
}

// NewEngine creates an inference Engine.
// logger is called for debug/info messages.
func NewEngine(detector *yolo.Detector, callback ResultCallback, logger func(string, ...any)) *Engine {
	return &Engine{
		detector: detector,
		callback: callback,
		frameCh:  make(chan *image.NRGBA, 1),
		stopCh:   make(chan struct{}),
		logger:   logger,
	}
}

// Start launches the inference goroutine.
func (e *Engine) Start() {
	e.wg.Add(1)
	go e.loop()
}

// Stop signals the inference loop to exit and waits for it.
func (e *Engine) Stop() {
	if e.stopped.CompareAndSwap(false, true) {
		close(e.stopCh)
	}
	e.wg.Wait()
}

// SubmitFrame queues a frame for inference.
// If a frame is already queued, it is replaced (frame-drop strategy).
func (e *Engine) SubmitFrame(img *image.NRGBA) {
	if img == nil || e.stopped.Load() {
		return
	}
	select {
	case e.frameCh <- img:
	default:
		// drain and replace with latest
		select {
		case <-e.frameCh:
		default:
		}
		select {
		case e.frameCh <- img:
		default:
		}
	}
}

func (e *Engine) loop() {
	defer e.wg.Done()
	for {
		select {
		case <-e.stopCh:
			return
		case img := <-e.frameCh:
			e.process(img)
		}
	}
}

func (e *Engine) process(img *image.NRGBA) {
	chw, err := nrgbaToChw(img)
	if err != nil {
		e.logger("[Engine] preprocessing error: %v", err)
		return
	}

	start := time.Now()
	detections, err := e.detector.Detect(chw, img.Bounds().Dx(), img.Bounds().Dy())
	if err != nil {
		e.logger("[Engine] inference error: %v", err)
		return
	}
	elapsed := time.Since(start)

	if e.callback != nil {
		e.callback(detections, elapsed)
	}
}

// nrgbaToChw converts an NRGBA image to a CHW float32 slice normalised [0,1].
func nrgbaToChw(img *image.NRGBA) ([]float32, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return nil, fmt.Errorf("empty image")
	}

	// channels * height * width
	out := make([]float32, 3*h*w)
	rOff := 0
	gOff := h * w
	bOff := 2 * h * w

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := img.PixOffset(b.Min.X+x, b.Min.Y+y)
			pix := img.Pix[idx : idx+4]
			pos := y*w + x
			out[rOff+pos] = float32(pix[0]) / 255.0
			out[gOff+pos] = float32(pix[1]) / 255.0
			out[bOff+pos] = float32(pix[2]) / 255.0
		}
	}
	return out, nil
}

// ScaleAndPad resizes src to fit dstW×dstH using nearest-neighbour, padding
// with grey to preserve aspect ratio.
func ScaleAndPad(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	srcB := src.Bounds()
	srcW, srcH := srcB.Dx(), srcB.Dy()
	if srcW == 0 || srcH == 0 {
		return image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	}

	scale := float64(dstW) / float64(srcW)
	if sh := float64(dstH) / float64(srcH); sh < scale {
		scale = sh
	}

	newW := int(float64(srcW) * scale)
	newH := int(float64(srcH) * scale)
	offX := (dstW - newW) / 2
	offY := (dstH - newH) / 2

	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	// fill grey
	grey := color.NRGBA{R: 114, G: 114, B: 114, A: 255}
	for i := range dst.Pix {
		if i%4 == 3 {
			dst.Pix[i] = grey.A
		} else if i%4 == 0 {
			dst.Pix[i] = grey.R
		} else if i%4 == 1 {
			dst.Pix[i] = grey.G
		} else {
			dst.Pix[i] = grey.B
		}
	}

	invScale := 1.0 / scale
	for dy := 0; dy < newH; dy++ {
		sy := int(float64(dy)*invScale) + srcB.Min.Y
		if sy >= srcB.Max.Y {
			sy = srcB.Max.Y - 1
		}
		for dx := 0; dx < newW; dx++ {
			sx := int(float64(dx)*invScale) + srcB.Min.X
			if sx >= srcB.Max.X {
				sx = srcB.Max.X - 1
			}
			srcIdx := src.PixOffset(sx, sy)
			dstIdx := dst.PixOffset(offX+dx, offY+dy)
			copy(dst.Pix[dstIdx:dstIdx+4], src.Pix[srcIdx:srcIdx+4])
		}
	}
	return dst
}
