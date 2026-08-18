// Command server is a standalone test binary for the AI runtime.
// It is NOT used on Android; use jni/bridge.go for the .so build.
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/itssimmons/ai-live-scan/runtime/internal/inference"
	"github.com/itssimmons/ai-live-scan/runtime/internal/server"
	"github.com/itssimmons/ai-live-scan/runtime/internal/yolo"
	ort "github.com/yalue/onnxruntime_go"
)

func main() {
	modelPath := flag.String("model", "yolov8n.onnx", "Path to ONNX model")
	addr := flag.String("addr", "127.0.0.1:8765", "WebSocket listen address")
	flag.Parse()

	logger := func(format string, args ...any) {
		log.Printf(format, args...)
	}

	logger("Initializing ONNX Runtime…")
	if err := ort.InitializeEnvironment(); err != nil {
		fmt.Fprintf(os.Stderr, "ONNX Runtime init error: %v\n", err)
		os.Exit(1)
	}
	defer ort.DestroyEnvironment()

	logger("Loading YOLO model: %s", *modelPath)
	det, err := yolo.NewDetector(*modelPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Model load error: %v\n", err)
		os.Exit(1)
	}
	defer det.Close()

	logger("Model loaded. Starting WebSocket server on %s", *addr)

	wsServer := server.NewServer(nil, logger)
	eng := inference.NewEngine(det, func(detections []yolo.Detection, d time.Duration) {
		wsServer.BroadcastDetection(detections, d)
		for _, det := range detections {
			logger("[YOLO] %s confidence=%.2f bbox=(%d,%d,%d,%d)",
				det.Class, det.Confidence, int(det.X), int(det.Y), int(det.Width), int(det.Height))
		}
		logger("[YOLO] %d objects detected inference=%dms", len(detections), d.Milliseconds())
	}, logger)
	wsServer.SetEngine(eng)

	eng.Start()
	defer eng.Stop()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	// Demo: push synthetic frames every 100ms
	go func() {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				img := image.NewNRGBA(image.Rect(0, 0, 640, 640))
				eng.SubmitFrame(img)
			}
		}
	}()

	if err := wsServer.Listen(ctx, *addr); err != nil {
		logger("Server error: %v", err)
	}
}
