package webrtc

// Server address shown on the landing page (questStreamReciever): the user
// opens the page on this PC and reads the local address to type it into
// the headset/other device browser, e.g.
//
//	IP Сервера: 192.168.0.98
//	Для начала стрима зайдите на: https://192.168.0.98:8889
//
// The placeholders __SERVER_IP__ / __SERVER_URL__ in the embedded landing
// page are replaced at serve time with this host's preferred LAN address
// and the configured listen port.

import (
	"bytes"
	"net"
	"strings"

	"github.com/bluenviron/mediamtx/internal/localip"
)

const (
	landingIPPlaceholder     = "__SERVER_IP__"
	landingURLPlaceholder    = "__SERVER_URL__"
	landingAltURLPlaceholder = "__SERVER_ALT_URL__"

	// advertised via mDNS by the questStreamReciever wrapper
	qsrHostName = "qsr.local"
)

func serverListenPort(address string) string {
	if _, port, err := net.SplitHostPort(address); err == nil && port != "" {
		return port
	}
	// Fallbacks for addresses without a host part, e.g. ":8889" is handled
	// above; a bare port or an unusual form lands here.
	if port := strings.TrimPrefix(strings.TrimSpace(address), ":"); port != "" {
		return port
	}
	return "8889"
}

func serverInfo(address string, encryption bool) (string, string, string) {
	ip := localip.Preferred()
	if ip == "" {
		ip = "127.0.0.1"
	}
	scheme := "http"
	if encryption {
		scheme = "https"
	}
	port := serverListenPort(address)
	url := scheme + "://" + ip + ":" + port
	altURL := scheme + "://" + qsrHostName + ":" + port
	return ip, url, altURL
}

func substituteServerInfo(body []byte, address string, encryption bool) []byte {
	ip, url, altURL := serverInfo(address, encryption)
	body = bytes.ReplaceAll(body, []byte(landingIPPlaceholder), []byte(ip))
	body = bytes.ReplaceAll(body, []byte(landingURLPlaceholder), []byte(url))
	body = bytes.ReplaceAll(body, []byte(landingAltURLPlaceholder), []byte(altURL))
	return body
}
