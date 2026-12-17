package webrtc

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func sameOriginRequest(ctx *gin.Context) bool {
	origin := ctx.Request.Header.Get("Origin")
	if origin == "" {
		return false
	}

	parsed, err := url.Parse(origin)
	if err != nil || parsed.User != nil || parsed.Host == "" {
		return false
	}

	expectedScheme := "http"
	if ctx.Request.TLS != nil {
		expectedScheme = "https"
	}
	return strings.EqualFold(parsed.Host, ctx.Request.Host) &&
		strings.EqualFold(parsed.Scheme, expectedScheme)
}

func (s *httpServer) writeRecordingError(ctx *gin.Context, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, errRecordingAlreadyActive), errors.Is(err, errRecordingStopping):
		status = http.StatusConflict
	case errors.Is(err, errRecordingNotActive):
		status = http.StatusNotFound
	case errors.Is(err, errRecordingNotOwner):
		status = http.StatusForbidden
	case errors.Is(err, errRecordingInvalidProfile):
		status = http.StatusBadRequest
	}
	s.writeErrorNoLog(ctx, status, err)
}

func decodeRecordingProfile(ctx *gin.Context) (recordingProfile, error) {
	profile := defaultRecordingProfile()
	decoder := json.NewDecoder(http.MaxBytesReader(ctx.Writer, ctx.Request.Body, 1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&profile); err != nil {
		if !errors.Is(err, io.EOF) {
			return recordingProfile{}, err
		}
		return profile, nil
	}

	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return recordingProfile{}, errors.New("request must contain a single JSON value")
		}
		return recordingProfile{}, err
	}
	defaultProfile := defaultRecordingProfile()
	if profile.Width == 0 {
		profile.Width = defaultProfile.Width
	}
	if profile.Height == 0 {
		profile.Height = defaultProfile.Height
	}
	return profile, nil
}

func (s *httpServer) onRecordingAPI(ctx *gin.Context, pathName string, action string, rawToken string) {
	if ctx.Request.Method != http.MethodPost {
		s.writeErrorNoLog(ctx, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	if !sameOriginRequest(ctx) {
		s.writeErrorNoLog(ctx, http.StatusForbidden, errors.New("request origin is not allowed"))
		return
	}
	if !s.checkAuthOutsideSession(ctx, pathName, false) {
		return
	}
	if s.recordings == nil {
		s.writeErrorNoLog(ctx, http.StatusServiceUnavailable, errors.New("recording is unavailable"))
		return
	}

	switch action {
	case "start":
		if rawToken != "" {
			s.writeErrorNoLog(ctx, http.StatusBadRequest, errors.New("unexpected recording token"))
			return
		}
		profile, err := decodeRecordingProfile(ctx)
		if err != nil {
			s.writeErrorNoLog(ctx, http.StatusBadRequest, err)
			return
		}
		token, err := s.recordings.start(pathName, profile)
		if err != nil {
			s.writeRecordingError(ctx, err)
			return
		}
		ctx.JSON(http.StatusCreated, gin.H{"token": token.String()})

	case "heartbeat", "stop", "status":
		token, err := uuid.Parse(rawToken)
		if err != nil {
			s.writeErrorNoLog(ctx, http.StatusBadRequest, errors.New("invalid recording token"))
			return
		}
		if action == "heartbeat" {
			if err := s.recordings.heartbeat(pathName, token); err != nil {
				s.writeRecordingError(ctx, err)
				return
			}
			ctx.Status(http.StatusNoContent)
			return
		}

		if action == "stop" {
			if err := s.recordings.stop(pathName, token); err != nil {
				s.writeRecordingError(ctx, err)
				return
			}
			ctx.JSON(http.StatusAccepted, gin.H{"state": "processing"})
			return
		}

		result, err := s.recordings.status(pathName, token)
		if err != nil {
			s.writeRecordingError(ctx, err)
			return
		}
		response := gin.H{
			"state":    result.state,
			"recorded": result.recorded,
		}
		if result.err != nil {
			response["error"] = result.err.Error()
		}
		ctx.JSON(http.StatusOK, response)
	}
}
