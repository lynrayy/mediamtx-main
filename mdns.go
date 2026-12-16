package main

// Minimal mDNS responder advertising qsr.local -> this host's LAN address,
// so other devices (e.g. a Quest headset on the same Wi-Fi/LAN) can open
// https://qsr.local:8889 instead of remembering the PC's IP address.
//
// It answers plain A/AAAA queries sent to the mDNS multicast group
// (224.0.0.251:5353 / ff02::fb:5353). No DNS-SD services are advertised.
// Failure to bind (another mDNS stack already owns the port exclusively)
// is not fatal: the IP address shown on the landing page keeps working.

import (
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/bluenviron/mediamtx/internal/localip"
)

const (
	mdnsGroup4 = "224.0.0.251"
	mdnsGroup6 = "ff02::fb"
	mdnsPort   = 5353

	qsrHostName = "qsr.local"

	mdnsTTL = 120

	dnsTypeA    = 1
	dnsTypeAAAA = 28
	dnsTypeANY  = 255
)

type qsrResponder struct {
	conns     []*net.UDPConn
	wg        sync.WaitGroup
	closeOnce sync.Once
}

func startQSRResponder() *qsrResponder {
	r := &qsrResponder{}
	var bindErrs []string

	if c, err := net.ListenMulticastUDP("udp4", nil,
		&net.UDPAddr{IP: net.ParseIP(mdnsGroup4), Port: mdnsPort}); err == nil {
		r.conns = append(r.conns, c)
	} else {
		bindErrs = append(bindErrs, err.Error())
	}

	if c, err := net.ListenMulticastUDP("udp6", nil,
		&net.UDPAddr{IP: net.ParseIP(mdnsGroup6), Port: mdnsPort}); err == nil {
		r.conns = append(r.conns, c)
	} else {
		bindErrs = append(bindErrs, err.Error())
	}

	if len(r.conns) == 0 {
		fmt.Printf(ui.mdnsUnavailable, strings.Join(bindErrs, "; "))
		return r
	}

	for _, c := range r.conns {
		r.wg.Add(1)
		go r.serve(c)
	}

	// Gratuitous announcements so LAN caches learn the name promptly.
	go func() {
		for range 3 {
			time.Sleep(250 * time.Millisecond)
			r.announce(mdnsTTL)
		}
	}()

	return r
}

func (r *qsrResponder) Close() {
	r.closeOnce.Do(func() {
		r.announce(0) // goodbye (TTL=0)
		for _, c := range r.conns {
			c.Close() //nolint:errcheck
		}
		r.wg.Wait()
	})
}

func (r *qsrResponder) serve(conn *net.UDPConn) {
	defer r.wg.Done()

	buf := make([]byte, 2048)
	for {
		n, sender, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		resp, unicast, ok := buildMDNSResponse(buf[:n], localip.Preferred())
		if !ok {
			continue
		}
		dest := sender
		if !unicast {
			if conn.LocalAddr().Network() == "udp6" {
				dest = &net.UDPAddr{IP: net.ParseIP(mdnsGroup6), Port: mdnsPort}
			} else {
				dest = &net.UDPAddr{IP: net.ParseIP(mdnsGroup4), Port: mdnsPort}
			}
		}
		_, _ = conn.WriteToUDP(resp, dest)
	}
}

func (r *qsrResponder) announce(ttl uint32) {
	ipStr := localip.Preferred()
	if ipStr == "" {
		return
	}
	pkt := buildAnswerPacket(0, nil, ipStr, ttl)
	for _, c := range r.conns {
		var dest *net.UDPAddr
		if c.LocalAddr().Network() == "udp6" {
			dest = &net.UDPAddr{IP: net.ParseIP(mdnsGroup6), Port: mdnsPort}
		} else {
			dest = &net.UDPAddr{IP: net.ParseIP(mdnsGroup4), Port: mdnsPort}
		}
		_, _ = c.WriteToUDP(pkt, dest)
	}
}

// --- DNS wire helpers ---

func readDNSName(packet []byte, offset int) (string, int, bool) {
	var labels []string
	next := -1
	jumps := 0

	for {
		if offset >= len(packet) || jumps > 10 {
			return "", 0, false
		}
		l := int(packet[offset])
		switch {
		case l == 0:
			offset++
			if next < 0 {
				next = offset
			}
			return strings.Join(labels, "."), next, true
		case l&0xc0 == 0xc0:
			if offset+1 >= len(packet) {
				return "", 0, false
			}
			ptr := int(binary.BigEndian.Uint16(packet[offset:offset+2]) & 0x3fff)
			if next < 0 {
				next = offset + 2
			}
			offset = ptr
			jumps++
		case l&0xc0 == 0:
			offset++
			if offset+l > len(packet) {
				return "", 0, false
			}
			labels = append(labels, string(packet[offset:offset+l]))
			offset += l
		default:
			return "", 0, false
		}
	}
}

func appendDNSName(dst []byte, name string) []byte {
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		dst = append(dst, byte(len(label)))
		dst = append(dst, label...)
	}
	return append(dst, 0)
}

func buildAnswerPacket(id uint16, questions []byte, ipStr string, ttl uint32) []byte {
	ip := net.ParseIP(ipStr).To4()
	if ip == nil {
		return nil
	}
	qdcount := uint16(0)
	if questions != nil {
		qdcount = 1
	}

	out := make([]byte, 12)
	binary.BigEndian.PutUint16(out[0:2], id)
	binary.BigEndian.PutUint16(out[2:4], 0x8400) // QR + AA
	binary.BigEndian.PutUint16(out[4:6], qdcount)
	binary.BigEndian.PutUint16(out[6:8], 1) // ANCOUNT

	out = append(out, questions...)

	out = appendDNSName(out, qsrHostName)
	var fixed [10]byte
	binary.BigEndian.PutUint16(fixed[0:2], dnsTypeA)
	binary.BigEndian.PutUint16(fixed[2:4], 0x8001) // cache-flush + IN
	binary.BigEndian.PutUint32(fixed[4:8], ttl)
	binary.BigEndian.PutUint16(fixed[8:10], 4)
	out = append(out, fixed[:]...)
	out = append(out, ip...)

	return out
}

// buildMDNSResponse parses a query packet and, for qsr.local A/ANY queries,
// builds a response packet. The second return value reports whether the
// response must be unicast (QU bit in the query). ok=false = stay silent.
func buildMDNSResponse(packet []byte, ipStr string) ([]byte, bool, bool) {
	if len(packet) < 12 {
		return nil, false, false
	}
	if binary.BigEndian.Uint16(packet[2:4])&0x8000 != 0 {
		return nil, false, false // not a query
	}
	qdcount := int(binary.BigEndian.Uint16(packet[4:6]))
	if qdcount == 0 {
		return nil, false, false
	}
	queryID := binary.BigEndian.Uint16(packet[0:2])

	offset := 12
	questionsStart := offset
	unicast := false
	matched := false
	nodata := false

	for i := 0; i < qdcount; i++ {
		name, next, ok := readDNSName(packet, offset)
		if !ok || next+4 > len(packet) {
			return nil, false, false
		}
		qtype := binary.BigEndian.Uint16(packet[next : next+2])
		qclass := binary.BigEndian.Uint16(packet[next+2 : next+4])
		offset = next + 4

		if qclass&0x8000 != 0 {
			unicast = true
		}
		qclass &= 0x7fff
		if qclass != 1 && qclass != 255 {
			continue
		}

		if strings.EqualFold(strings.TrimSuffix(name, "."), qsrHostName) {
			switch qtype {
			case dnsTypeA, dnsTypeANY:
				matched = true
			case dnsTypeAAAA:
				nodata = true
			}
		}
	}
	questions := packet[questionsStart:offset]

	var resp []byte
	id := uint16(0)
	if unicast {
		id = queryID
	}

	if matched {
		resp = buildAnswerPacket(id, questions, ipStr, mdnsTTL)
		if resp == nil {
			return nil, false, false
		}
		// Answer packet encodes one question; fix QDCOUNT for the
		// (rare) multi-question case by counting echoed questions.
		binary.BigEndian.PutUint16(resp[4:6], uint16(qdcount))
		return resp, unicast, true
	}

	if nodata {
		// NODATA response (ANCOUNT=0) so resolvers do not wait on AAAA.
		resp = make([]byte, 12)
		binary.BigEndian.PutUint16(resp[0:2], id)
		binary.BigEndian.PutUint16(resp[2:4], 0x8400)
		binary.BigEndian.PutUint16(resp[4:6], uint16(qdcount))
		resp = append(resp, questions...)
		return resp, unicast, true
	}

	return nil, false, false
}
