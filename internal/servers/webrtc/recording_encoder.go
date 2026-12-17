package webrtc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
)

const (
	recordingVideoBitrate  = 10000
	recordingAudioBitrate  = 192
	recordingDefaultWidth  = 1920
	recordingDefaultHeight = 1080
)

type recordingProfile struct {
	FrameRate int `json:"frameRate"`
	Width     int `json:"width"`
	Height    int `json:"height"`
}

type recordingEncoder func([]string, string, recordingProfile) error

func defaultRecordingProfile() recordingProfile {
	return recordingProfile{
		FrameRate: 60,
		Width:     recordingDefaultWidth,
		Height:    recordingDefaultHeight,
	}
}

func (p recordingProfile) validate() error {
	if p.FrameRate != 30 && p.FrameRate != 60 {
		return fmt.Errorf("%w: frame rate must be 30 or 60", errRecordingInvalidProfile)
	}
	if p.Width < 320 || p.Width > 3840 || p.Width%2 != 0 ||
		p.Height < 180 || p.Height > 2160 || p.Height%2 != 0 {
		return fmt.Errorf("%w: dimensions must be even and within 320x180..3840x2160", errRecordingInvalidProfile)
	}
	return nil
}

func readRecordingInit(path string) (*fmp4.Init, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() < 16 {
		return nil, fmt.Errorf("file is too small to contain an fMP4 init section")
	}

	header := make([]byte, 8)
	if _, err := io.ReadFull(file, header); err != nil {
		return nil, err
	}
	if !bytes.Equal(header[4:], []byte("ftyp")) {
		return nil, fmt.Errorf("fMP4 ftyp box not found")
	}
	ftypSize := uint64(header[0])<<24 | uint64(header[1])<<16 |
		uint64(header[2])<<8 | uint64(header[3])
	if ftypSize < 8 || ftypSize > 16<<20 || int64(ftypSize+8) > info.Size() {
		return nil, fmt.Errorf("invalid fMP4 ftyp box size")
	}

	if _, err := file.Seek(int64(ftypSize), io.SeekStart); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(file, header); err != nil {
		return nil, err
	}
	if !bytes.Equal(header[4:], []byte("moov")) {
		return nil, fmt.Errorf("fMP4 moov box not found")
	}
	moovSize := uint64(header[0])<<24 | uint64(header[1])<<16 |
		uint64(header[2])<<8 | uint64(header[3])
	if moovSize < 8 || moovSize > 16<<20 || int64(ftypSize+moovSize) > info.Size() {
		return nil, fmt.Errorf("invalid fMP4 moov box size")
	}

	initData := make([]byte, ftypSize+moovSize)
	if _, err := file.ReadAt(initData, 0); err != nil {
		return nil, err
	}

	var init fmp4.Init
	if err := init.Unmarshal(bytes.NewReader(initData)); err != nil {
		return nil, fmt.Errorf("unable to parse fMP4 init section: %w", err)
	}
	return &init, nil
}

func recordingHasAudio(path string) (bool, error) {
	init, err := readRecordingInit(path)
	if err != nil {
		return false, fmt.Errorf("unable to inspect recording segment %q: %w", filepath.Base(path), err)
	}
	hasVideo := false
	hasAudio := false
	for _, track := range init.Tracks {
		if track.Codec.IsVideo() {
			hasVideo = true
		} else {
			hasAudio = true
		}
	}
	if !hasVideo {
		return false, fmt.Errorf("recording segment %q contains no video track", filepath.Base(path))
	}
	return hasAudio, nil
}

func runFFmpeg(executable string, workingDir string, args ...string) error {
	command := exec.CommandContext(context.Background(), executable, args...)
	command.Dir = workingDir
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		details := strings.TrimSpace(stderr.String())
		if details == "" {
			return fmt.Errorf("FFmpeg failed: %w", err)
		}
		return fmt.Errorf("FFmpeg failed: %w: %s", err, details)
	}
	return nil
}

func encodeRecordingSegments(
	segments []string,
	output string,
	profile recordingProfile,
) error {
	if err := profile.validate(); err != nil {
		return err
	}
	if len(segments) == 0 {
		return fmt.Errorf("no recording segments to encode")
	}

	executable, err := ffmpegExecutablePath()
	if err != nil {
		return fmt.Errorf("unable to prepare embedded FFmpeg: %w", err)
	}

	workDir := filepath.Join(filepath.Dir(output), "transcode")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return fmt.Errorf("unable to create recording transcode directory: %w", err)
	}

	concatList := strings.Builder{}
	for index, segment := range segments {
		hasAudio, err := recordingHasAudio(segment)
		if err != nil {
			return err
		}

		normalized := fmt.Sprintf("segment-%06d.mp4", index)
		videoFilter := fmt.Sprintf(
			"fps=%d,scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,setsar=1",
			profile.FrameRate,
			profile.Width,
			profile.Height,
			profile.Width,
			profile.Height,
		)
		args := []string{
			"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
			"-i", segment,
		}
		if !hasAudio {
			args = append(args,
				"-f", "lavfi",
				"-i", "anullsrc=channel_layout=stereo:sample_rate=48000",
			)
		}
		args = append(args, "-map", "0:v:0")
		if hasAudio {
			args = append(args, "-map", "0:a:0")
		} else {
			args = append(args, "-map", "1:a:0", "-shortest")
		}
		args = append(args,
			"-vf", videoFilter,
			"-c:v", "libx264",
			"-preset", "fast",
			"-pix_fmt", "yuv420p",
			"-b:v", fmt.Sprintf("%dk", recordingVideoBitrate),
			"-maxrate", fmt.Sprintf("%dk", recordingVideoBitrate),
			"-bufsize", fmt.Sprintf("%dk", 2*recordingVideoBitrate),
			"-tag:v", "avc1",
			"-r", fmt.Sprint(profile.FrameRate),
			"-fps_mode", "cfr",
			"-c:a", "aac",
			"-b:a", fmt.Sprintf("%dk", recordingAudioBitrate),
			"-ac", "2",
			"-ar", "48000",
			"-movflags", "+faststart",
			"-f", "mp4",
			normalized,
		)
		if err := runFFmpeg(executable, workDir, args...); err != nil {
			return fmt.Errorf("unable to normalize segment %q: %w", filepath.Base(segment), err)
		}
		concatList.WriteString("file '")
		concatList.WriteString(normalized)
		concatList.WriteString("'\n")
	}

	listPath := filepath.Join(workDir, "segments.txt")
	if err := os.WriteFile(listPath, []byte(concatList.String()), 0o600); err != nil {
		return fmt.Errorf("unable to write recording segment list: %w", err)
	}
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "concat", "-safe", "0", "-i", "segments.txt",
		"-map", "0:v:0", "-map", "0:a:0",
		"-c", "copy", "-tag:v", "avc1",
		"-movflags", "+faststart", "-f", "mp4", output,
	}
	if err := runFFmpeg(executable, workDir, args...); err != nil {
		return fmt.Errorf("unable to join normalized recording segments: %w", err)
	}
	info, err := os.Stat(output)
	if err != nil {
		return fmt.Errorf("FFmpeg did not produce the final recording: %w", err)
	}
	if info.Size() == 0 {
		return fmt.Errorf("FFmpeg produced an empty final recording")
	}
	return nil
}
