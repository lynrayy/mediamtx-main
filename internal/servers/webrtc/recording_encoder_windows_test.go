//go:build windows && amd64 && embedded_ffmpeg

package webrtc

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

func TestEncodeRecordingSegmentsNormalizesAndJoins(t *testing.T) {
	ffprobe := os.Getenv("QSR_FFPROBE_PATH")
	if ffprobe == "" {
		t.Skip("set QSR_FFPROBE_PATH to run the FFmpeg integration test")
	}

	ffmpeg, err := ffmpegExecutablePath()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	first := filepath.Join(dir, "source-h264.mp4")
	second := filepath.Join(dir, "source-h265.mp4")

	if err := runFFmpeg(ffmpeg, dir,
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "lavfi", "-i", "color=c=red:s=320x240:r=24:d=1",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=1",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-ac", "1", "-b:a", "64k",
		"-movflags", "+faststart", "-f", "mp4", first,
	); err != nil {
		t.Fatal(err)
	}
	if err := runFFmpeg(ffmpeg, dir,
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-f", "lavfi", "-i", "color=c=blue:s=640x480:r=48:d=1",
		"-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-an", "-movflags", "+faststart", "-f", "mp4", second,
	); err != nil {
		t.Fatal(err)
	}

	output := filepath.Join(dir, "joined.mp4")
	profile := recordingProfile{FrameRate: 30, Width: 1280, Height: 720}
	if err := encodeRecordingSegments([]string{first, second}, output, profile); err != nil {
		t.Fatal(err)
	}

	command := exec.Command(ffprobe,
		"-v", "error",
		"-show_entries", "stream=codec_type,codec_name,codec_tag_string,width,height,avg_frame_rate,channels,sample_rate",
		"-show_entries", "format=duration",
		"-of", "json",
		output,
	)
	byts, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}

	var result struct {
		Streams []struct {
			CodecType  string `json:"codec_type"`
			CodecName  string `json:"codec_name"`
			CodecTag   string `json:"codec_tag_string"`
			Width      int    `json:"width"`
			Height     int    `json:"height"`
			FrameRate  string `json:"avg_frame_rate"`
			Channels   int    `json:"channels"`
			SampleRate string `json:"sample_rate"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if err := json.Unmarshal(byts, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Streams) != 2 {
		t.Fatalf("expected one video and one audio stream, got %d: %s", len(result.Streams), byts)
	}
	var video, audio *struct {
		CodecType  string `json:"codec_type"`
		CodecName  string `json:"codec_name"`
		CodecTag   string `json:"codec_tag_string"`
		Width      int    `json:"width"`
		Height     int    `json:"height"`
		FrameRate  string `json:"avg_frame_rate"`
		Channels   int    `json:"channels"`
		SampleRate string `json:"sample_rate"`
	}
	for i := range result.Streams {
		stream := &result.Streams[i]
		switch stream.CodecType {
		case "video":
			video = stream
		case "audio":
			audio = stream
		}
	}
	if video == nil || video.CodecName != "h264" || video.CodecTag != "avc1" ||
		video.Width != profile.Width || video.Height != profile.Height ||
		video.FrameRate != "30/1" {
		t.Fatalf("unexpected normalized video stream: %+v", video)
	}
	if audio == nil || audio.CodecName != "aac" ||
		audio.Channels != 2 || audio.SampleRate != "48000" {
		t.Fatalf("unexpected normalized audio stream: %+v", audio)
	}
	duration, err := strconv.ParseFloat(result.Format.Duration, 64)
	if err != nil {
		t.Fatal(err)
	}
	if duration < 1.9 || duration > 2.2 {
		t.Fatalf("expected joined duration around 2s, got %.3f", duration)
	}
}
