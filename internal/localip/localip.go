// Package localip finds this host's LAN IPv4 addresses.
//
// Tunnel/VPN addresses (198.18.0.0/15, 100.64.0.0/10, ...) are deliberately
// not treated as LAN addresses: a device on the same Wi-Fi/LAN cannot reach
// them, so they must never be advertised to users (questStreamReciever
// prints them in the console and on the landing page).
package localip

import (
	"net"
)

// IsRFC1918 reports whether ip is in a private LAN range
// (10/8, 172.16/12, 192.168/16).
func IsRFC1918(ip net.IP) bool {
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	switch {
	case ip4[0] == 10:
		return true
	case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
		return true
	case ip4[0] == 192 && ip4[1] == 168:
		return true
	}
	return false
}

// All returns all RFC1918 IPv4 addresses of up, non-loopback interfaces,
// in interface order, without duplicates.
func All() []string {
	var ret []string
	seen := make(map[string]struct{})

	ifaces, err := net.Interfaces()
	if err != nil {
		return ret
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if !IsRFC1918(ip) {
				continue
			}
			s := ip.To4().String()
			if _, ok := seen[s]; !ok {
				seen[s] = struct{}{}
				ret = append(ret, s)
			}
		}
	}
	return ret
}

// Preferred returns the LAN address to advertise first. It asks the routing
// table (a UDP Dial sends no packets) and accepts the result only if it is
// an RFC1918 address; with a VPN up the route may point at a tunnel
// adapter, in which case the first RFC1918 interface address is used.
// Returns "" when no LAN address exists.
func Preferred() string {
	if conn, err := net.Dial("udp", "8.8.8.8:80"); err == nil {
		defer conn.Close() //nolint:errcheck
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && IsRFC1918(addr.IP) {
			return addr.IP.To4().String()
		}
	}
	for _, ip := range All() {
		return ip
	}
	return ""
}
