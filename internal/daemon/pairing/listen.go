// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package pairing is what a phone needs to reach the daemon: the address to
// listen on, the certificate, the token and the QR code.
package pairing

// Listen address selection: by default the detected local IP, never the
// wildcard address without an explicit --listen.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// DefaultPort is the default listen port.
const DefaultPort = 7342

// LocalAddr is a usable address of an interface.
type LocalAddr struct {
	Iface     string
	IP        net.IP
	LinkLocal bool
	// Unstable marks an IPv6 address that changes over time: temporary
	// (privacy extensions, RFC 8981) or deprecated. It is kept out of the
	// certificate SAN so that the certificate (and its pinned
	// fingerprint) does not change with it.
	Unstable bool
}

// LocalAddrs lists the addresses of the interfaces that are up, without
// loopback. Same selection as the listen_addrs check of redeck doctor.
// IPv6 addresses flagged temporary or deprecated by the kernel are marked
// Unstable; when the flags cannot be read (netlink refused), every
// non-link-local IPv6 address is marked Unstable (conservative).
func LocalAddrs() ([]LocalAddr, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	unstable, uerr := unstableIPv6()
	var out []LocalAddr
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.IsLoopback() {
				continue
			}
			la := LocalAddr{
				Iface:     ifc.Name,
				IP:        ipn.IP,
				LinkLocal: ipn.IP.IsLinkLocalUnicast(),
			}
			if ipn.IP.To4() == nil && !la.LinkLocal {
				la.Unstable = uerr != nil || unstable[ipn.IP.String()]
			}
			out = append(out, la)
		}
	}
	return out, nil
}

// unstableIPv6 returns the IPv6 addresses the kernel flags temporary
// (IFA_F_TEMPORARY) or deprecated (IFA_F_DEPRECATED), read with an
// RTM_GETADDR netlink dump (standard library and x/sys constants only).
func unstableIPv6() (map[string]bool, error) {
	rib, err := syscall.NetlinkRIB(syscall.RTM_GETADDR, syscall.AF_INET6)
	if err != nil {
		return nil, err
	}
	msgs, err := syscall.ParseNetlinkMessage(rib)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for i := range msgs {
		m := &msgs[i]
		if m.Header.Type == syscall.NLMSG_DONE {
			break
		}
		if m.Header.Type != syscall.RTM_NEWADDR || len(m.Data) < syscall.SizeofIfAddrmsg {
			continue
		}
		// struct ifaddrmsg: family, prefixlen, flags, scope, index.
		flags := uint32(m.Data[2])
		attrs, err := syscall.ParseNetlinkRouteAttr(m)
		if err != nil {
			continue
		}
		var ip net.IP
		for _, a := range attrs {
			switch a.Attr.Type {
			case syscall.IFA_ADDRESS:
				if len(a.Value) == net.IPv6len {
					ip = net.IP(append([]byte(nil), a.Value...))
				}
			case unix.IFA_FLAGS:
				// The 32-bit flags supersede the 8-bit field.
				if len(a.Value) >= 4 {
					flags = binary.NativeEndian.Uint32(a.Value)
				}
			}
		}
		if ip != nil && flags&(unix.IFA_F_TEMPORARY|unix.IFA_F_DEPRECATED) != 0 {
			out[ip.String()] = true
		}
	}
	return out, nil
}

// ErrNoLocalIP is returned when no usable local address is found.
var ErrNoLocalIP = errors.New("no usable local IP address")

// pickDefault chooses the default listen IP: a private IPv4 first, then
// any IPv4, then a stable global IPv6, then an unstable one; link-local
// addresses never.
func pickDefault(addrs []LocalAddr) (net.IP, error) {
	var v4, v6, v6u net.IP
	for _, a := range addrs {
		if a.LinkLocal {
			continue
		}
		if ip4 := a.IP.To4(); ip4 != nil {
			if ip4.IsPrivate() {
				return ip4, nil
			}
			if v4 == nil {
				v4 = ip4
			}
		} else if a.Unstable {
			if v6u == nil {
				v6u = a.IP
			}
		} else if v6 == nil {
			v6 = a.IP
		}
	}
	if v4 != nil {
		return v4, nil
	}
	if v6 != nil {
		return v6, nil
	}
	if v6u != nil {
		return v6u, nil
	}
	return nil, ErrNoLocalIP
}

// Listen is the resolved listen configuration.
type Listen struct {
	IP       net.IP // listen IP (may be the wildcard)
	Port     int
	Wildcard bool     // 0.0.0.0 or ::, explicitly requested
	PairIP   net.IP   // address put in the pairing URL
	HostIPs  []net.IP // addresses accepted in the Host header and in the certificate SAN
}

// Addr returns the address to pass to net.Listen.
func (l Listen) Addr() string { return net.JoinHostPort(l.IP.String(), strconv.Itoa(l.Port)) }

// Hosts returns the accepted Host header values ("ip:port", lowercase,
// IPv6 in brackets).
func (l Listen) Hosts() []string {
	var out []string
	for _, ip := range l.HostIPs {
		out = append(out,
			strings.ToLower(net.JoinHostPort(ip.String(), strconv.Itoa(l.Port))))
		if ip.IsLoopback() {
			out = append(out, "localhost:"+strconv.Itoa(l.Port))
		}
	}
	return out
}

// parseListen parses "ip" or "ip:port".
func parseListen(spec string) (net.IP, int, error) {
	host, port := spec, DefaultPort
	if h, p, err := net.SplitHostPort(spec); err == nil {
		port, err = strconv.Atoi(p)
		if err != nil || port <= 0 || port > 65535 {
			return nil, 0, fmt.Errorf("invalid port %q", p)
		}
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	ip := net.ParseIP(host)
	if ip == nil {
		return nil, 0, fmt.Errorf(
			"invalid listen address %q (an IP address is required)", spec)
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	return ip, port, nil
}

// ResolveListen parses --listen ("", "ip" or "ip:port", IPv6 as
// "[ip]:port"). Empty means the detected local IP on DefaultPort. The
// wildcard address is used only when given explicitly.
func ResolveListen(spec string, addrs func() ([]LocalAddr, error)) (Listen, error) {
	l := Listen{Port: DefaultPort}
	var err error
	if spec != "" {
		if l.IP, l.Port, err = parseListen(spec); err != nil {
			return l, err
		}
	} else {
		local, err := addrs()
		if err != nil {
			return l, err
		}
		if l.IP, err = pickDefault(local); err != nil {
			return l, err
		}
	}
	if !l.IP.IsUnspecified() {
		l.HostIPs = []net.IP{l.IP}
		l.PairIP = l.IP
		return l, nil
	}

	l.Wildcard = true
	local, err := addrs()
	if err != nil {
		return l, err
	}
	// Temporary and deprecated IPv6 addresses rotate (privacy
	// extensions): listing them would regenerate the certificate, and
	// change its pinned fingerprint, every time one appears.
	for _, a := range local {
		if ip4 := a.IP.To4(); ip4 != nil {
			l.HostIPs = append(l.HostIPs, ip4)
		} else if !a.LinkLocal && !a.Unstable {
			l.HostIPs = append(l.HostIPs, a.IP)
		}
	}
	loopback := net.IPv4(127, 0, 0, 1).To4()
	l.HostIPs = append(l.HostIPs, loopback, net.IPv6loopback)
	if l.PairIP, err = pickDefault(local); err != nil {
		l.PairIP = loopback
	}
	return l, nil
}
