//go:build windows && amd64 && embedded_ffmpeg

package webrtc

import _ "embed"

//go:embed ffmpeg.exe.gz
var embeddedFFmpegGzip []byte
