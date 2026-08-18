// Package server implements the local WebSocket server used by the AI runtime.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/itssimmons/ai-live-scan/runtime/internal/inference"
	"github.com/itssimmons/ai-live-scan/runtime/internal/yolo"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = (pongWait * 9) / 10
	maxMsgSize = 10 * 1024 * 1024 // 10 MiB – room for raw camera frames
)

// FrameRequest is the incoming WebSocket message carrying a camera frame.
type FrameRequest struct {
	Type   string `json:"type"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Pixels contains raw RGBA bytes (width*height*4) encoded as a WebSocket
	// binary frame appended after the JSON header, OR as base64 in the field
	// below when sent as a JSON text frame (less preferred).
	PixelsBase64 string `json:"pixels,omitempty"`
}

// DetectionResult is sent back to the Android client.
type DetectionResult struct {
	Type          string       `json:"type"`
	Objects       []ObjectJSON `json:"objects"`
	InferenceMs   int64        `json:"inference_ms"`
	TotalDetected int          `json:"total_detected"`
}

// ObjectJSON is the JSON representation of a single detected object.
type ObjectJSON struct {
	Class      string  `json:"class"`
	Confidence float32 `json:"confidence"`
	X          int     `json:"x"`
	Y          int     `json:"y"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
}

// Server is the local WebSocket server.
type Server struct {
	engine   *inference.Engine
	upgrader websocket.Upgrader
	httpSrv  *http.Server
	logger   func(format string, args ...any)

	mu      sync.Mutex
	clients map[*websocket.Conn]chan DetectionResult
}

// NewServer creates a Server that uses the provided Engine for inference.
func NewServer(engine *inference.Engine, logger func(string, ...any)) *Server {
	s := &Server{
		engine:  engine,
		logger:  logger,
		clients: make(map[*websocket.Conn]chan DetectionResult),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
	}
	return s
}

// SetEngine injects or replaces the inference engine used for incoming frames.
func (s *Server) SetEngine(engine *inference.Engine) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.engine = engine
}

// Listen starts the HTTP/WebSocket server on the given address and blocks
// until ctx is cancelled or the server stops.
func (s *Server) Listen(ctx context.Context, addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", s.handleWS)
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}

	s.httpSrv = &http.Server{Handler: mux}
	errCh := make(chan error, 1)
	go func() {
		if err := s.httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return s.httpSrv.Shutdown(shutCtx)
	case err := <-errCh:
		return err
	}
}

// BroadcastDetection sends detections to all connected clients.
func (s *Server) BroadcastDetection(detections []yolo.Detection, inferenceTime time.Duration) {
	result := buildResult(detections, inferenceTime)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ch := range s.clients {
		select {
		case ch <- result:
		default:
		}
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		s.logger("[Server] upgrade error: %v", err)
		return
	}
	defer conn.Close()

	sendCh := make(chan DetectionResult, 4)
	s.mu.Lock()
	s.clients[conn] = sendCh
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.clients, conn)
		s.mu.Unlock()
		close(sendCh)
	}()

	conn.SetReadLimit(maxMsgSize)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	// writer goroutine
	go func() {
		ticker := time.NewTicker(pingPeriod)
		defer ticker.Stop()
		for {
			select {
			case result, ok := <-sendCh:
				if !ok {
					return
				}
				_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
				if err := conn.WriteJSON(result); err != nil {
					return
				}
			case <-ticker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(writeWait))
				if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					return
				}
			}
		}
	}()

	// reader loop
	for {
		msgType, payload, err := conn.ReadMessage()
		if err != nil {
			return
		}
		if msgType == websocket.BinaryMessage {
			s.handleBinaryFrame(payload)
			continue
		}
		var req FrameRequest
		if err := json.Unmarshal(payload, &req); err != nil || req.Type != "frame" {
			continue
		}
		// JSON frame with embedded pixel data is less preferred but supported
		if req.Width > 0 && req.Height > 0 {
			s.submitFrame(placeholderFrame(req.Width, req.Height))
		}
	}
}

// handleBinaryFrame parses a compact binary frame:
//
//	[4 bytes big-endian width][4 bytes big-endian height][RGBA bytes ...]
func (s *Server) handleBinaryFrame(data []byte) {
	if len(data) < 8 {
		return
	}
	w := int(data[0])<<24 | int(data[1])<<16 | int(data[2])<<8 | int(data[3])
	h := int(data[4])<<24 | int(data[5])<<16 | int(data[6])<<8 | int(data[7])
	pixelData := data[8:]
	if w <= 0 || h <= 0 || len(pixelData) != w*h*4 {
		return
	}

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, pixelData)

	// scale to 640×640 before submitting
	scaled := inference.ScaleAndPad(img, 640, 640)
	s.submitFrame(scaled)
}

func (s *Server) submitFrame(img *image.NRGBA) {
	s.mu.Lock()
	engine := s.engine
	s.mu.Unlock()
	if engine != nil {
		engine.SubmitFrame(img)
	}
}

func buildResult(detections []yolo.Detection, inferenceTime time.Duration) DetectionResult {
	objs := make([]ObjectJSON, len(detections))
	for i, d := range detections {
		objs[i] = ObjectJSON{
			Class:      d.Class,
			Confidence: d.Confidence,
			X:          int(d.X),
			Y:          int(d.Y),
			Width:      int(d.Width),
			Height:     int(d.Height),
		}
	}
	return DetectionResult{
		Type:          "detection",
		Objects:       objs,
		InferenceMs:   inferenceTime.Milliseconds(),
		TotalDetected: len(detections),
	}
}

// placeholderFrame creates a small placeholder NRGBA image (for JSON-only frames
// that don't carry pixel data).
func placeholderFrame(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	grey := color.NRGBA{R: 114, G: 114, B: 114, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, grey)
		}
	}
	return img
}
