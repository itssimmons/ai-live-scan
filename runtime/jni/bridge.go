//go:build android

// Package main is the JNI entry point for the AI runtime shared library.
// It exposes C-callable symbols that Kotlin/JNI can invoke.
package main

/*
#cgo LDFLAGS: -landroid -llog
#include <jni.h>
#include <android/log.h>
#include <stdlib.h>

static void android_log(int prio, const char* tag, const char* msg) {
    __android_log_print(prio, tag, "%s", msg);
}

static const char* get_string_utf_chars(JNIEnv* env, jstring s) {
    if (s == NULL) {
        return NULL;
    }
    return (*env)->GetStringUTFChars(env, s, 0);
}

static void release_string_utf_chars(JNIEnv* env, jstring s, const char* chars) {
    if (s != NULL && chars != NULL) {
        (*env)->ReleaseStringUTFChars(env, s, chars);
    }
}
*/
import "C"

import (
	"context"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"github.com/itssimmons/ai-live-scan/runtime/internal/inference"
	"github.com/itssimmons/ai-live-scan/runtime/internal/lifecycle"
	"github.com/itssimmons/ai-live-scan/runtime/internal/server"
	"github.com/itssimmons/ai-live-scan/runtime/internal/yolo"
	ort "github.com/yalue/onnxruntime_go"
)

// runtimeState holds all global runtime state.
type runtimeState struct {
	manager    *lifecycle.Manager
	detector   *yolo.Detector
	engine     *inference.Engine
	wsServer   *server.Server
	cancelFunc context.CancelFunc
	serverDone chan struct{}
}

var (
	state   *runtimeState
	stateMu sync.Mutex
)

const logTag = "AIRuntime"

func logAndroid(prio int, msg string) {
	cs := C.CString(msg)
	ct := C.CString(logTag)
	C.android_log(C.int(prio), ct, cs)
	C.free(unsafe.Pointer(cs))
	C.free(unsafe.Pointer(ct))
}

func logInfo(format string, args ...any) {
	logAndroid(4 /* ANDROID_LOG_INFO */, fmt.Sprintf(format, args...))
}

func logError(format string, args ...any) {
	logAndroid(6 /* ANDROID_LOG_ERROR */, fmt.Sprintf(format, args...))
}

//export Java_com_ailiscan_runtime_AIRuntimeController_startRuntime
func Java_com_ailiscan_runtime_AIRuntimeController_startRuntime(env *C.JNIEnv, cls C.jclass, modelPathJ C.jstring, portJ C.jint) C.jboolean {
	_ = cls
	stateMu.Lock()
	defer stateMu.Unlock()

	if state != nil {
		logInfo("Runtime already running")
		return C.JNI_TRUE
	}

	cModelPath := C.get_string_utf_chars(env, modelPathJ)
	if cModelPath == nil {
		logError("Model path is null")
		return C.JNI_FALSE
	}
	modelPath := C.GoString(cModelPath)
	C.release_string_utf_chars(env, modelPathJ, cModelPath)

	port := int(portJ)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	logInfo("Starting AI runtime on %s", addr)

	if err := ort.InitializeEnvironment(); err != nil {
		logError("Failed to initialize ONNX Runtime: %v", err)
		return C.JNI_FALSE
	}

	det, err := yolo.NewDetector(modelPath)
	if err != nil {
		logError("Failed to load model: %v", err)
		ort.DestroyEnvironment()
		return C.JNI_FALSE
	}

	mgr := lifecycle.NewManager()
	wsServer := server.NewServer(nil, logInfo)
	eng := inference.NewEngine(det, func(detections []yolo.Detection, d time.Duration) {
		wsServer.BroadcastDetection(detections, d)
		for _, det := range detections {
			logInfo("[YOLO] %s confidence=%.2f bbox=(%d,%d,%d,%d)",
				det.Class, det.Confidence, int(det.X), int(det.Y), int(det.Width), int(det.Height))
		}
		logInfo("[YOLO] %d objects detected inference=%dms", len(detections), d.Milliseconds())
	}, logInfo)
	wsServer.SetEngine(eng)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := wsServer.Listen(ctx, addr); err != nil {
			logError("WebSocket server error: %v", err)
		}
	}()

	eng.Start()
	mgr.Run()

	state = &runtimeState{
		manager:    mgr,
		detector:   det,
		engine:     eng,
		wsServer:   wsServer,
		cancelFunc: cancel,
		serverDone: done,
	}

	logInfo("AI runtime started")
	return C.JNI_TRUE
}

//export Java_com_ailiscan_runtime_AIRuntimeController_stopRuntime
func Java_com_ailiscan_runtime_AIRuntimeController_stopRuntime(env *C.JNIEnv, cls C.jclass) {
	_ = env
	_ = cls
	stateMu.Lock()
	if state == nil {
		stateMu.Unlock()
		return
	}
	current := state
	state = nil
	stateMu.Unlock()

	logInfo("Stopping AI runtime")
	current.cancelFunc()
	<-current.serverDone
	current.engine.Stop()
	_ = current.detector.Close()
	ort.DestroyEnvironment()
	current.manager.Stop()
	logInfo("AI runtime stopped")
}

//export Java_com_ailiscan_runtime_AIRuntimeController_pauseRuntime
func Java_com_ailiscan_runtime_AIRuntimeController_pauseRuntime(env *C.JNIEnv, cls C.jclass) {
	_ = env
	_ = cls
	stateMu.Lock()
	defer stateMu.Unlock()
	if state != nil {
		state.manager.Idle()
		logInfo("AI runtime paused")
	}
}

//export Java_com_ailiscan_runtime_AIRuntimeController_resumeRuntime
func Java_com_ailiscan_runtime_AIRuntimeController_resumeRuntime(env *C.JNIEnv, cls C.jclass) {
	_ = env
	_ = cls
	stateMu.Lock()
	defer stateMu.Unlock()
	if state != nil {
		state.manager.Run()
		logInfo("AI runtime resumed")
	}
}

//export Java_com_ailiscan_runtime_AIRuntimeController_isRuntimeReady
func Java_com_ailiscan_runtime_AIRuntimeController_isRuntimeReady(env *C.JNIEnv, cls C.jclass) C.jboolean {
	_ = env
	_ = cls
	stateMu.Lock()
	defer stateMu.Unlock()
	if state != nil && state.manager.IsRunning() {
		return C.JNI_TRUE
	}
	return C.JNI_FALSE
}

func main() {} // required for buildmode=c-shared
