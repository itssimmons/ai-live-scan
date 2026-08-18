// Package yolo implements YOLO object detection on top of ONNX Runtime.
package yolo

import (
	"fmt"
	"math"
	"sort"

	ort "github.com/yalue/onnxruntime_go"
)

const (
	inputWidth  = 640
	inputHeight = 640
	numClasses  = 80
	// YOLOv8 output: [1, 84, 8400]  (84 = 4 bbox + 80 classes)
	numBoxes = 8400

	defaultConfThreshold = 0.25
	defaultNMSThreshold  = 0.45
)

// CocoClasses contains the 80 COCO class names in index order.
var CocoClasses = [numClasses]string{
	"person", "bicycle", "car", "motorcycle", "airplane", "bus", "train",
	"truck", "boat", "traffic light", "fire hydrant", "stop sign",
	"parking meter", "bench", "bird", "cat", "dog", "horse", "sheep",
	"cow", "elephant", "bear", "zebra", "giraffe", "backpack", "umbrella",
	"handbag", "tie", "suitcase", "frisbee", "skis", "snowboard",
	"sports ball", "kite", "baseball bat", "baseball glove", "skateboard",
	"surfboard", "tennis racket", "bottle", "wine glass", "cup", "fork",
	"knife", "spoon", "bowl", "banana", "apple", "sandwich", "orange",
	"broccoli", "carrot", "hot dog", "pizza", "donut", "cake", "chair",
	"couch", "potted plant", "bed", "dining table", "toilet", "tv",
	"laptop", "mouse", "remote", "keyboard", "cell phone", "microwave",
	"oven", "toaster", "sink", "refrigerator", "book", "clock", "vase",
	"scissors", "teddy bear", "hair drier", "toothbrush",
}

// Detection represents a single detected object.
type Detection struct {
	Class      string
	ClassIndex int
	Confidence float32
	X, Y       float32 // top-left corner (pixels, original image space)
	Width      float32
	Height     float32
}

// Detector wraps an ONNX session and performs YOLO inference.
type Detector struct {
	session     *ort.DynamicAdvancedSession
	inputShape  ort.Shape
	outputShape ort.Shape
	confThresh  float32
	nmsThresh   float32
}

// NewDetector loads the YOLO ONNX model from modelPath.
func NewDetector(modelPath string) (*Detector, error) {
	inputShape := ort.NewShape(1, 3, inputHeight, inputWidth)
	outputShape := ort.NewShape(1, 84, numBoxes)

	session, err := ort.NewDynamicAdvancedSession(
		modelPath,
		[]string{"images"},
		[]string{"output0"},
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("creating ONNX session: %w", err)
	}

	return &Detector{
		session:     session,
		inputShape:  inputShape,
		outputShape: outputShape,
		confThresh:  defaultConfThreshold,
		nmsThresh:   defaultNMSThreshold,
	}, nil
}

// Close releases the ONNX session resources.
func (d *Detector) Close() error {
	return d.session.Destroy()
}

// Detect runs inference on the provided RGB float32 slice (1×3×640×640, CHW).
// imgW and imgH are the original image dimensions used to scale bboxes back.
func (d *Detector) Detect(chw []float32, imgW, imgH int) ([]Detection, error) {
	inputTensor, err := ort.NewTensor(ort.NewShape(1, 3, inputHeight, inputWidth), chw)
	if err != nil {
		return nil, fmt.Errorf("creating input tensor: %w", err)
	}
	defer inputTensor.Destroy()

	outputData := make([]float32, 1*84*numBoxes)
	outputTensor, err := ort.NewTensor(ort.NewShape(1, 84, numBoxes), outputData)
	if err != nil {
		return nil, fmt.Errorf("creating output tensor: %w", err)
	}
	defer outputTensor.Destroy()

	err = d.session.Run(
		[]ort.ArbitraryTensor{inputTensor},
		[]ort.ArbitraryTensor{outputTensor},
	)
	if err != nil {
		return nil, fmt.Errorf("running inference: %w", err)
	}

	raw := outputTensor.GetData()
	return d.postprocess(raw, imgW, imgH), nil
}

// postprocess converts the raw [1,84,8400] output to Detection slices.
func (d *Detector) postprocess(raw []float32, imgW, imgH int) []Detection {
	scaleX := float32(imgW) / float32(inputWidth)
	scaleY := float32(imgH) / float32(inputHeight)

	type candidate struct {
		Detection
		score float32
	}
	var candidates []candidate

	// raw layout: [84][8400] in row-major (first dim stripped)
	for i := 0; i < numBoxes; i++ {
		cx := raw[0*numBoxes+i]
		cy := raw[1*numBoxes+i]
		bw := raw[2*numBoxes+i]
		bh := raw[3*numBoxes+i]

		// find best class score
		bestScore := float32(0)
		bestClass := 0
		for c := 0; c < numClasses; c++ {
			score := raw[(4+c)*numBoxes+i]
			if score > bestScore {
				bestScore = score
				bestClass = c
			}
		}

		if bestScore < d.confThresh {
			continue
		}

		x := (cx - bw/2) * scaleX
		y := (cy - bh/2) * scaleY
		w := bw * scaleX
		h := bh * scaleY

		candidates = append(candidates, candidate{
			Detection: Detection{
				Class:      CocoClasses[bestClass],
				ClassIndex: bestClass,
				Confidence: bestScore,
				X:          x,
				Y:          y,
				Width:      w,
				Height:     h,
			},
			score: bestScore,
		})
	}

	// NMS
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})

	kept := make([]Detection, 0, len(candidates))
	suppressed := make([]bool, len(candidates))
	for i := range candidates {
		if suppressed[i] {
			continue
		}
		kept = append(kept, candidates[i].Detection)
		for j := i + 1; j < len(candidates); j++ {
			if suppressed[j] {
				continue
			}
			if iou(candidates[i].Detection, candidates[j].Detection) > d.nmsThresh {
				suppressed[j] = true
			}
		}
	}
	return kept
}

func iou(a, b Detection) float32 {
	ax2 := a.X + a.Width
	ay2 := a.Y + a.Height
	bx2 := b.X + b.Width
	by2 := b.Y + b.Height

	interX1 := float32(math.Max(float64(a.X), float64(b.X)))
	interY1 := float32(math.Max(float64(a.Y), float64(b.Y)))
	interX2 := float32(math.Min(float64(ax2), float64(bx2)))
	interY2 := float32(math.Min(float64(ay2), float64(by2)))

	if interX2 <= interX1 || interY2 <= interY1 {
		return 0
	}

	interArea := (interX2 - interX1) * (interY2 - interY1)
	aArea := a.Width * a.Height
	bArea := b.Width * b.Height
	union := aArea + bArea - interArea
	if union <= 0 {
		return 0
	}
	return interArea / union
}
