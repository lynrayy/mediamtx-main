package webrtc

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func ffmpegExecutablePath() (string, error) {
	if len(embeddedFFmpegGzip) == 0 {
		return "", errors.New("this build does not contain FFmpeg")
	}

	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("unable to locate user cache directory: %w", err)
	}
	hash := sha256.Sum256(embeddedFFmpegGzip)
	dir := filepath.Join(cacheDir, "questStreamReciever", "ffmpeg")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("unable to create FFmpeg cache directory: %w", err)
	}

	executable := filepath.Join(dir, "ffmpeg-"+hex.EncodeToString(hash[:8])+".exe")
	if info, err := os.Stat(executable); err == nil && info.Size() > 0 {
		return executable, nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("unable to inspect cached FFmpeg: %w", err)
	}

	temp, err := os.CreateTemp(dir, "ffmpeg-*.tmp")
	if err != nil {
		return "", fmt.Errorf("unable to create temporary FFmpeg file: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	reader, err := gzip.NewReader(bytes.NewReader(embeddedFFmpegGzip))
	if err != nil {
		temp.Close()
		return "", fmt.Errorf("unable to open embedded FFmpeg archive: %w", err)
	}
	_, copyErr := io.Copy(temp, reader)
	readerErr := reader.Close()
	closeErr := temp.Close()
	if copyErr != nil {
		return "", fmt.Errorf("unable to extract embedded FFmpeg: %w", copyErr)
	}
	if readerErr != nil {
		return "", fmt.Errorf("unable to close embedded FFmpeg archive: %w", readerErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("unable to close extracted FFmpeg: %w", closeErr)
	}

	if err := os.Rename(tempPath, executable); err != nil {
		if info, statErr := os.Stat(executable); statErr == nil && info.Size() > 0 {
			return executable, nil
		}
		return "", fmt.Errorf("unable to install extracted FFmpeg: %w", err)
	}
	return executable, nil
}
