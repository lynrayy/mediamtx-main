package main

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
)

func buildTestQuery(id uint16, name string, qtype uint16, unicast bool) []byte {
	out := make([]byte, 12)
	binary.BigEndian.PutUint16(out[0:2], id)
	binary.BigEndian.PutUint16(out[4:6], 1) // QDCOUNT
	out = appendDNSName(out, name)
	qclass := uint16(1)
	if unicast {
		qclass |= 0x8000
	}
	var fixed [4]byte
	binary.BigEndian.PutUint16(fixed[0:2], qtype)
	binary.BigEndian.PutUint16(fixed[2:4], qclass)
	return append(out, fixed[:]...)
}

func TestBuildMDNSResponseA(t *testing.T) {
	ipStr := "192.168.0.98"
	pkt := buildTestQuery(0x1234, "qsr.local", dnsTypeA, false)

	resp, unicast, ok := buildMDNSResponse(pkt, ipStr)
	if !ok {
		t.Fatal("expected ok for qsr.local A query")
	}
	if unicast {
		t.Fatal("multicast query must not request unicast response")
	}
	if binary.BigEndian.Uint16(resp[6:8]) != 1 {
		t.Fatalf("ANCOUNT = %d, want 1", binary.BigEndian.Uint16(resp[6:8]))
	}
	wantIP := net.ParseIP(ipStr).To4()
	if !bytes.HasSuffix(resp, wantIP) {
		t.Fatalf("response does not end with %v: %v", wantIP, resp)
	}
}

func TestBuildMDNSResponseUnicastQU(t *testing.T) {
	pkt := buildTestQuery(0xabcd, "QSR.local", dnsTypeA, true)

	resp, unicast, ok := buildMDNSResponse(pkt, "10.0.0.5")
	if !ok {
		t.Fatal("expected ok (case-insensitive name match)")
	}
	if !unicast {
		t.Fatal("QU bit must request unicast response")
	}
	if binary.BigEndian.Uint16(resp[0:2]) != 0xabcd {
		t.Fatalf("unicast response ID = %#x, want query ID %#x",
			binary.BigEndian.Uint16(resp[0:2]), 0xabcd)
	}
}

func TestBuildMDNSResponseAAAAAndOthers(t *testing.T) {
	// AAAA -> NODATA (ok, ANCOUNT=0)
	resp, _, ok := buildMDNSResponse(buildTestQuery(0, "qsr.local", dnsTypeAAAA, false), "10.0.0.5")
	if !ok {
		t.Fatal("AAAA query: expected NODATA response")
	}
	if binary.BigEndian.Uint16(resp[6:8]) != 0 {
		t.Fatalf("AAAA ANCOUNT = %d, want 0", binary.BigEndian.Uint16(resp[6:8]))
	}

	// other host -> silence
	if _, _, ok := buildMDNSResponse(buildTestQuery(0, "other.local", dnsTypeA, false), "10.0.0.5"); ok {
		t.Fatal("other.local must not be answered")
	}

	// garbage -> silence
	if _, _, ok := buildMDNSResponse([]byte{1, 2, 3}, "10.0.0.5"); ok {
		t.Fatal("garbage packet must not be answered")
	}

	// no LAN IP known -> silence for A
	if _, _, ok := buildMDNSResponse(buildTestQuery(0, "qsr.local", dnsTypeA, false), ""); ok {
		t.Fatal("A query with unknown IP must not be answered")
	}
}
