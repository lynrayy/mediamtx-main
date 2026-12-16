package webrtc

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSubstituteServerInfo(t *testing.T) {
	body := []byte("IP: __SERVER_IP__ URL: __SERVER_URL__")

	out := string(substituteServerInfo(body, ":8889", true))
	require.NotContains(t, out, "__SERVER_")
	require.Contains(t, out, ":8889")
	require.Contains(t, out, "https://")
	require.True(t, strings.HasPrefix(out, "IP: "), out)

	altBody := []byte("ALT: __SERVER_ALT_URL__")
	altOut := string(substituteServerInfo(altBody, ":8889", true))
	require.Equal(t, "ALT: https://qsr.local:8889", altOut)

	out = string(substituteServerInfo(body, "127.0.0.1:9999", false))
	require.Contains(t, out, ":9999")
	require.Contains(t, out, "http://")
	require.NotContains(t, out, "https://")
}

func TestLandingShowsServerAddress(t *testing.T) {
	s := initializeTestServer(t)
	defer s.Close()

	tr := &http.Transport{}
	defer tr.CloseIdleConnections()
	hc := &http.Client{Transport: tr}

	req, err := http.NewRequest(http.MethodGet, "http://localhost:8886/", nil)
	require.NoError(t, err)

	res, err := hc.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()

	byts, err := io.ReadAll(res.Body)
	require.NoError(t, err)

	body := string(byts)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.NotContains(t, body, "__SERVER_IP__")
	require.NotContains(t, body, "__SERVER_URL__")
	require.NotContains(t, body, "__SERVER_ALT_URL__")
	require.Contains(t, body, "qsr.local")
	// configured listen port of the test server
	require.Contains(t, body, ":8886")
	require.Contains(t, body, "server-info")
}
