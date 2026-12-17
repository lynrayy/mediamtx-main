package webrtc

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/bluenviron/mediamtx/internal/conf"
	"github.com/bluenviron/mediamtx/internal/logger"
)

type recordingCoreMock struct {
	mu         sync.Mutex
	record     bool
	recordPath string
}

func (c *recordingCoreMock) Log(logger.Level, string, ...any) {}

func (c *recordingCoreMock) APIConfigPathsPatch(_ string, in conf.OptionalPath) error {
	byts, err := json.Marshal(in.Values)
	if err != nil {
		return err
	}
	var patch struct {
		Record     *bool   `json:"record"`
		RecordPath *string `json:"recordPath"`
	}
	if err := json.Unmarshal(byts, &patch); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if patch.Record != nil {
		c.record = *patch.Record
	}
	if patch.RecordPath != nil {
		c.recordPath = *patch.RecordPath
	}
	return nil
}

func (c *recordingCoreMock) APIConfigSnapshot() *conf.Conf {
	c.mu.Lock()
	defer c.mu.Unlock()
	return &conf.Conf{
		Paths: map[string]*conf.Path{
			"screen": {
				Record:     c.record,
				RecordPath: c.recordPath,
			},
		},
	}
}

func TestRecordingOwnerControlsSession(t *testing.T) {
	recordingsDir := t.TempDir()
	core := &recordingCoreMock{}
	controller := newRecordingController(core)
	controller.recordingsDir = recordingsDir

	token, err := controller.start("screen", defaultRecordingProfile())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := controller.start("screen", defaultRecordingProfile()); !errors.Is(err, errRecordingAlreadyActive) {
		t.Fatalf("expected active-recording error, got %v", err)
	}

	otherToken := uuid.New()
	if err := controller.heartbeat("screen", otherToken); !errors.Is(err, errRecordingNotOwner) {
		t.Fatalf("expected non-owner heartbeat to be rejected, got %v", err)
	}
	if _, err := controller.status("other", token); !errors.Is(err, errRecordingNotOwner) {
		t.Fatalf("expected a token to be scoped to its path, got %v", err)
	}
	if err := controller.stop("screen", otherToken); !errors.Is(err, errRecordingNotOwner) {
		t.Fatalf("expected non-owner stop to be rejected, got %v", err)
	}
	if !core.APIConfigSnapshot().Paths["screen"].Record {
		t.Fatal("non-owner changed the active recording state")
	}

	if err := controller.stop("screen", token); err != nil {
		t.Fatal(err)
	}
	result := waitForRecordingResult(t, controller, "screen", token)
	if result.state != "empty" || result.recorded {
		t.Fatal("expected no file when the source produced no media")
	}
	if core.APIConfigSnapshot().Paths["screen"].Record {
		t.Fatal("owner failed to stop the recording")
	}
	if _, err := os.Stat(filepath.Join(recordingsDir, ".pending", token.String())); !os.IsNotExist(err) {
		t.Fatalf("temporary recording directory was not removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(recordingsDir, ".pending")); !os.IsNotExist(err) {
		t.Fatalf("empty pending directory was not removed: %v", err)
	}
}

func TestRemoveRecordingTempDirWaitsForOtherSessions(t *testing.T) {
	pendingDir := filepath.Join(t.TempDir(), ".pending")
	first := filepath.Join(pendingDir, "first")
	second := filepath.Join(pendingDir, "second")
	if err := os.MkdirAll(first, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(second, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := removeRecordingTempDir(first); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(second); err != nil {
		t.Fatalf("another session's pending files were removed: %v", err)
	}
	if _, err := os.Stat(pendingDir); err != nil {
		t.Fatalf("pending root was removed while another session exists: %v", err)
	}

	if err := removeRecordingTempDir(second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(pendingDir); !os.IsNotExist(err) {
		t.Fatalf("pending root remained after all sessions were removed: %v", err)
	}
}

func TestRecordingStopFinalizesOutput(t *testing.T) {
	recordingsDir := t.TempDir()
	core := &recordingCoreMock{}
	controller := newRecordingController(core)
	controller.recordingsDir = recordingsDir

	token, err := controller.start("screen", recordingProfile{
		FrameRate: 30,
		Width:     1280,
		Height:    720,
	})
	if err != nil {
		t.Fatal(err)
	}
	startedAt := controller.active.startedAt
	controller.encoder = func(paths []string, output string, profile recordingProfile) error {
		if len(paths) != 1 || profile.FrameRate != 30 || profile.Width != 1280 || profile.Height != 720 {
			t.Errorf("unexpected encoder input: paths=%v profile=%+v", paths, profile)
		}
		return os.WriteFile(output, []byte("H.265 recording"), 0o600)
	}

	tempFile := filepath.Join(recordingsDir, ".pending", token.String(), "screen", "stream.mp4")
	if err := os.MkdirAll(filepath.Dir(tempFile), 0o755); err != nil {
		t.Fatal(err)
	}
	want := []byte("recorded media")
	if err := os.WriteFile(tempFile, want, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := controller.stop("screen", token); err != nil {
		t.Fatal(err)
	}
	result := waitForRecordingResult(t, controller, "screen", token)
	if result.state != "saved" || !result.recorded {
		t.Fatal("expected a recording file to be finalized")
	}

	output := filepath.Join(recordingsDir, startedAt.Format("2006.01.02 15-04")+".mp4")
	got, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "H.265 recording" {
		t.Fatalf("finalized recording contents differ: got %q", got)
	}
	if _, err := os.Stat(filepath.Join(recordingsDir, ".pending")); !os.IsNotExist(err) {
		t.Fatalf("empty pending directory was not removed after finalization: %v", err)
	}
}

func waitForRecordingResult(
	t *testing.T,
	controller *recordingController,
	pathName string,
	token uuid.UUID,
) recordingResult {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		result, err := controller.status(pathName, token)
		if err != nil {
			t.Fatal(err)
		}
		if result.state != "recording" && result.state != "processing" {
			return result
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("timed out waiting for recording finalization")
	return recordingResult{}
}

func TestRecordingProfileValidation(t *testing.T) {
	if err := defaultRecordingProfile().validate(); err != nil {
		t.Fatalf("default recording profile is invalid: %v", err)
	}
	if err := (recordingProfile{FrameRate: 24, Width: 1920, Height: 1080}).validate(); !errors.Is(err, errRecordingInvalidProfile) {
		t.Fatalf("expected unsupported frame rate to be rejected, got %v", err)
	}
	if err := (recordingProfile{FrameRate: 60, Width: 1919, Height: 1080}).validate(); !errors.Is(err, errRecordingInvalidProfile) {
		t.Fatalf("expected odd dimensions to be rejected, got %v", err)
	}
}

func TestReserveRecordingPathAddsCollisionIndex(t *testing.T) {
	dir := t.TempDir()
	startedAt := time.Date(2026, 12, 17, 2, 46, 0, 0, time.Local)
	first, releaseFirst, err := reserveRecordingPath(dir, startedAt, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseFirst()

	expected := filepath.Join(dir, "2026.12.17 02-46.mp4")
	if first != expected {
		t.Fatalf("unexpected first recording path: %q", first)
	}

	second, releaseSecond, err := reserveRecordingPath(dir, startedAt, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseSecond()

	expected = filepath.Join(dir, "2026.12.17 02-46 (1).mp4")
	if second != expected {
		t.Fatalf("unexpected concurrently reserved recording path: %q", second)
	}

	if err := releaseFirst(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := releaseSecond(); err != nil {
		t.Fatal(err)
	}
	third, releaseThird, err := reserveRecordingPath(dir, startedAt, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseThird()
	if third != expected {
		t.Fatalf("unexpected path after a filename collision: %q", third)
	}
}
