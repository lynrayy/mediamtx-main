package webrtc

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/bluenviron/mediamtx/internal/conf"
	"github.com/bluenviron/mediamtx/internal/logger"
)

const (
	recordingLeaseDuration = 2 * time.Minute
	recordingStopTimeout   = 10 * time.Second
	recordingResultTTL     = 10 * time.Minute
	recordingMaxResults    = 64
)

var (
	errRecordingAlreadyActive  = errors.New("a recording is already active")
	errRecordingNotActive      = errors.New("recording is not active")
	errRecordingNotOwner       = errors.New("recording belongs to another viewer")
	errRecordingStopping       = errors.New("recording is already stopping")
	errRecordingInvalidProfile = errors.New("invalid recording profile")
)

type recordingCore interface {
	logger.Writer
	APIConfigPathsPatch(string, conf.OptionalPath) error
	APIConfigSnapshot() *conf.Conf
}

type activeRecording struct {
	token         uuid.UUID
	pathName      string
	tempDir       string
	recordingsDir string
	recordPath    string
	startedAt     time.Time
	lastHeartbeat time.Time
	stopping      bool
	profile       recordingProfile
	done          chan struct{}
}

type recordingResult struct {
	pathName   string
	state      string
	recorded   bool
	err        error
	finishedAt time.Time
}

type recordingController struct {
	core recordingCore

	mu            sync.Mutex
	active        *activeRecording
	timer         *time.Timer
	recordingsDir string
	encoder       recordingEncoder
	finished      map[uuid.UUID]recordingResult
}

func newRecordingController(core recordingCore) *recordingController {
	return &recordingController{
		core:    core,
		encoder: encodeRecordingSegments,
	}
}

func recordingPathPatch(enabled bool, recordPath string) (conf.OptionalPath, error) {
	byts, err := json.Marshal(map[string]any{
		"record":                enabled,
		"recordPath":            recordPath,
		"recordFormat":          "fmp4",
		"recordSegmentDuration": "24h",
		"recordDeleteAfter":     "0s",
	})
	if err != nil {
		return conf.OptionalPath{}, err
	}

	var patch conf.OptionalPath
	err = json.Unmarshal(byts, &patch)
	return patch, err
}

func (r *recordingController) setPathRecording(pathName string, enabled bool, recordPath string) error {
	patch, err := recordingPathPatch(enabled, recordPath)
	if err != nil {
		return err
	}

	if err := r.core.APIConfigPathsPatch(pathName, patch); err != nil {
		return err
	}

	deadline := time.Now().Add(recordingStopTimeout)
	for time.Now().Before(deadline) {
		snapshot := r.core.APIConfigSnapshot()
		if pathConf, ok := snapshot.Paths[pathName]; ok &&
			pathConf.Record == enabled &&
			(!enabled || pathConf.RecordPath == recordPath) {
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}

	return fmt.Errorf("timed out waiting for recording configuration to reload")
}

func (r *recordingController) start(
	pathName string,
	profile recordingProfile,
) (uuid.UUID, error) {
	if err := profile.validate(); err != nil {
		return uuid.Nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.active != nil {
		return uuid.Nil, errRecordingAlreadyActive
	}

	executable, err := os.Executable()
	if err != nil {
		return uuid.Nil, fmt.Errorf("unable to locate executable: %w", err)
	}

	recordingsDir := r.recordingsDir
	if recordingsDir == "" {
		recordingsDir = filepath.Join(filepath.Dir(executable), "recordings")
	}
	if err := os.MkdirAll(recordingsDir, 0o755); err != nil {
		return uuid.Nil, fmt.Errorf("unable to create recordings directory: %w", err)
	}

	token, err := uuid.NewRandom()
	if err != nil {
		return uuid.Nil, fmt.Errorf("unable to create recording token: %w", err)
	}

	tempDir := filepath.Join(recordingsDir, ".pending", token.String())
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		return uuid.Nil, fmt.Errorf("unable to create temporary recording directory: %w", err)
	}

	recordPath := filepath.Join(tempDir, "%path", "%Y-%m-%d_%H-%M-%S-%f")
	if err := r.setPathRecording(pathName, true, recordPath); err != nil {
		disableErr := r.setPathRecording(pathName, false, recordPath)
		if disableErr == nil {
			if removeErr := removeRecordingTempDir(tempDir); removeErr != nil {
				r.core.Log(logger.Error, "unable to remove temporary recording directory: %v", removeErr)
			}
		} else {
			r.core.Log(logger.Error, "unable to disable recording after start failure: %v", disableErr)
		}
		return uuid.Nil, fmt.Errorf("unable to start recording: %w", err)
	}

	now := time.Now()
	r.active = &activeRecording{
		token:         token,
		pathName:      pathName,
		tempDir:       tempDir,
		recordingsDir: recordingsDir,
		recordPath:    recordPath,
		startedAt:     now,
		lastHeartbeat: now,
		profile:       profile,
		done:          make(chan struct{}),
	}
	r.resetLeaseLocked(r.active)
	return token, nil
}

func (r *recordingController) resetLeaseLocked(session *activeRecording) {
	if r.timer != nil {
		r.timer.Stop()
	}

	token := session.token
	r.timer = time.AfterFunc(recordingLeaseDuration, func() {
		r.expire(token)
	})
}

func (r *recordingController) heartbeat(pathName string, token uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.active == nil {
		return errRecordingNotActive
	}
	if r.active.token != token || r.active.pathName != pathName {
		return errRecordingNotOwner
	}
	if r.active.stopping {
		return errRecordingStopping
	}

	r.active.lastHeartbeat = time.Now()
	r.resetLeaseLocked(r.active)
	return nil
}

func (r *recordingController) expire(token uuid.UUID) {
	r.mu.Lock()
	session := r.active
	if session == nil || session.token != token {
		r.mu.Unlock()
		return
	}

	remaining := recordingLeaseDuration - time.Since(session.lastHeartbeat)
	if remaining > 0 {
		r.timer = time.AfterFunc(remaining, func() {
			r.expire(token)
		})
		r.mu.Unlock()
		return
	}
	pathName := session.pathName
	r.mu.Unlock()

	if err := r.stop(pathName, token); err != nil {
		r.core.Log(logger.Error, "unable to stop abandoned recording: %v", err)
	}
}

func findRecordingFiles(root string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) && path == root {
				return nil
			}
			return err
		}
		if !entry.IsDir() && filepath.Ext(path) == ".mp4" {
			paths = append(paths, path)
		}
		return nil
	})
	sort.Strings(paths)
	return paths, err
}

func recordingFilesSignature(paths []string) (string, error) {
	var signature string
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return "", err
		}
		signature += fmt.Sprintf("%s:%d:%d\n", path, info.Size(), info.ModTime().UnixNano())
	}
	return signature, nil
}

func waitForRecordingFiles(root string) ([]string, error) {
	startedAt := time.Now()
	deadline := startedAt.Add(recordingStopTimeout)
	var previousSignature string
	stableChecks := 0

	for time.Now().Before(deadline) {
		paths, err := findRecordingFiles(root)
		if err != nil {
			return nil, fmt.Errorf("unable to inspect temporary recording: %w", err)
		}
		if len(paths) == 0 {
			if time.Since(startedAt) >= 2*time.Second {
				return nil, nil
			}
		} else {
			signature, err := recordingFilesSignature(paths)
			if err != nil {
				return nil, fmt.Errorf("unable to inspect recording file: %w", err)
			}
			if signature == previousSignature {
				stableChecks++
				if stableChecks >= 20 {
					return paths, nil
				}
			} else {
				previousSignature = signature
				stableChecks = 0
			}
		}
		time.Sleep(100 * time.Millisecond)
	}

	return nil, fmt.Errorf("timed out waiting for recording files to close")
}

func reserveRecordingPath(
	recordingsDir string,
	startedAt time.Time,
	reserved map[string]struct{},
) (string, func() error, error) {
	base := startedAt.Format("2006.01.02 15-04")
	for index := 0; ; index++ {
		name := base
		if index > 0 {
			name += fmt.Sprintf(" (%d)", index)
		}
		path := filepath.Join(recordingsDir, name+".mp4")
		if _, ok := reserved[path]; ok {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", nil, fmt.Errorf("unable to inspect recording destination: %w", err)
		}

		reservationPath := path + ".reserve"
		file, err := os.OpenFile(reservationPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", nil, fmt.Errorf("unable to reserve recording destination: %w", err)
		}
		if err := file.Close(); err != nil {
			_ = os.Remove(reservationPath)
			return "", nil, fmt.Errorf("unable to close recording reservation: %w", err)
		}

		if _, err := os.Stat(path); err == nil {
			_ = os.Remove(reservationPath)
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(reservationPath)
			return "", nil, fmt.Errorf("unable to inspect recording destination: %w", err)
		}

		release := func() error {
			err := os.Remove(reservationPath)
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		return path, release, nil
	}
}

func (r *recordingController) finish(
	session *activeRecording,
	state string,
	recorded bool,
	err error,
) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.active == session {
		r.active = nil
		if r.timer != nil {
			r.timer.Stop()
			r.timer = nil
		}
	}
	if r.finished == nil {
		r.finished = make(map[uuid.UUID]recordingResult)
	}
	now := time.Now()
	for token, result := range r.finished {
		if now.Sub(result.finishedAt) > recordingResultTTL {
			delete(r.finished, token)
		}
	}
	r.finished[session.token] = recordingResult{
		pathName:   session.pathName,
		state:      state,
		recorded:   recorded,
		err:        err,
		finishedAt: now,
	}
	for len(r.finished) > recordingMaxResults {
		var oldestToken uuid.UUID
		var oldest time.Time
		for token, result := range r.finished {
			if oldest.IsZero() || result.finishedAt.Before(oldest) {
				oldestToken = token
				oldest = result.finishedAt
			}
		}
		delete(r.finished, oldestToken)
	}
	close(session.done)
}

func (r *recordingController) status(pathName string, token uuid.UUID) (recordingResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.active != nil && r.active.token == token {
		if r.active.pathName != pathName {
			return recordingResult{}, errRecordingNotOwner
		}
		state := "recording"
		if r.active.stopping {
			state = "processing"
		}
		return recordingResult{state: state}, nil
	}
	if result, ok := r.finished[token]; ok {
		if time.Since(result.finishedAt) > recordingResultTTL {
			delete(r.finished, token)
			return recordingResult{}, errRecordingNotActive
		}
		if result.pathName != pathName {
			return recordingResult{}, errRecordingNotOwner
		}
		return result, nil
	}
	return recordingResult{}, errRecordingNotActive
}

func (r *recordingController) stop(pathName string, token uuid.UUID) error {
	r.mu.Lock()
	session := r.active
	if session == nil {
		result, ok := r.finished[token]
		if ok && time.Since(result.finishedAt) > recordingResultTTL {
			delete(r.finished, token)
			ok = false
		}
		r.mu.Unlock()
		if ok {
			if result.pathName != pathName {
				return errRecordingNotOwner
			}
			return nil
		}
		return errRecordingNotActive
	}
	if session.token != token || session.pathName != pathName {
		r.mu.Unlock()
		return errRecordingNotOwner
	}
	if session.stopping {
		r.mu.Unlock()
		return nil
	}
	session.stopping = true
	if r.timer != nil {
		r.timer.Stop()
	}
	r.mu.Unlock()

	if err := r.setPathRecording(session.pathName, false, session.recordPath); err != nil {
		r.mu.Lock()
		if r.active == session {
			session.stopping = false
			session.lastHeartbeat = time.Now()
			r.resetLeaseLocked(session)
		}
		r.mu.Unlock()
		return fmt.Errorf("unable to stop recording: %w", err)
	}

	go r.finalize(session)
	return nil
}

func removeRecordingTempDir(tempDir string) error {
	if err := os.RemoveAll(tempDir); err != nil {
		return fmt.Errorf("unable to remove temporary recording directory: %w", err)
	}

	pendingDir := filepath.Dir(tempDir)
	entries, err := os.ReadDir(pendingDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("unable to inspect pending recordings directory: %w", err)
	}
	if len(entries) != 0 {
		return nil
	}

	if err := os.Remove(pendingDir); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		entries, readErr := os.ReadDir(pendingDir)
		if errors.Is(readErr, fs.ErrNotExist) {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("unable to inspect pending recordings directory: %w", readErr)
		}
		if len(entries) != 0 {
			return nil
		}
		return fmt.Errorf("unable to remove empty pending recordings directory: %w", err)
	}

	return nil
}

func (r *recordingController) finalize(session *activeRecording) {
	paths, err := waitForRecordingFiles(session.tempDir)
	if err != nil {
		r.core.Log(logger.Error, "unable to collect recording segments: %v", err)
		r.finish(session, "failed", false, err)
		return
	}
	if len(paths) == 0 {
		if err := removeRecordingTempDir(session.tempDir); err != nil {
			err = fmt.Errorf("unable to remove empty recording directory: %w", err)
			r.core.Log(logger.Error, "%v", err)
			r.finish(session, "failed", false, err)
			return
		}
		r.finish(session, "empty", false, nil)
		return
	}

	dst, release, err := reserveRecordingPath(
		session.recordingsDir,
		session.startedAt,
		nil,
	)
	if err != nil {
		r.core.Log(logger.Error, "unable to reserve recording destination: %v", err)
		r.finish(session, "failed", false, err)
		return
	}

	output := filepath.Join(session.tempDir, "recording.mp4")
	if err := r.encoder(paths, output, session.profile); err != nil {
		if releaseErr := release(); releaseErr != nil {
			r.core.Log(logger.Error, "unable to release recording destination reservation: %v", releaseErr)
		}
		r.core.Log(logger.Error, "unable to encode recording; original segments kept in %q: %v", session.tempDir, err)
		r.finish(session, "failed", false, err)
		return
	}
	if err := os.Rename(output, dst); err != nil {
		if releaseErr := release(); releaseErr != nil {
			r.core.Log(logger.Error, "unable to release recording destination reservation: %v", releaseErr)
		}
		err = fmt.Errorf("unable to finalize recording file: %w", err)
		r.core.Log(logger.Error, "unable to finalize recording; original segments kept in %q: %v", session.tempDir, err)
		r.finish(session, "failed", false, err)
		return
	}
	if err := release(); err != nil {
		r.core.Log(logger.Error, "unable to release recording destination reservation: %v", err)
	}
	if err := removeRecordingTempDir(session.tempDir); err != nil {
		r.core.Log(logger.Error, "unable to clean temporary recording directory: %v", err)
	}
	r.finish(session, "saved", true, nil)
}

func (r *recordingController) close() {
	r.mu.Lock()
	if r.active == nil {
		r.mu.Unlock()
		return
	}
	pathName := r.active.pathName
	token := r.active.token
	session := r.active
	r.mu.Unlock()

	if err := r.stop(pathName, token); err != nil {
		r.core.Log(logger.Error, "unable to finalize recording during shutdown: %v", err)
		return
	}
	<-session.done
}
