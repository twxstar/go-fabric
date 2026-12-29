// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 The go-fabric Authors.

package bridge

import (
	"fmt"
	"log/slog"
	"net"
	"strconv"

	"thingfabric.dev/go-fabric/internal/portbind"
	"thingfabric.dev/go-fabric/transport/tcp"
	"thingfabric.dev/go-fabric/transport/udp"
)

// TCPConfig selects the Matter TCP transport (ADR 0019). Incoming opens
// a TCP listener on the UDP socket's port; Outgoing declares that this
// node may open TCP connections itself. Both are advertised in the
// operational record's T key (bit 1 client, bit 2 server), which is
// absent when neither is set. The zero value is TCP off — matter.js NetworkServer.resolveTcpConfig with
// nothing configured (NetworkServer.ts:282-297 at 2fc8945be) — and leaves the bridge
// exactly as it was before TCP existed.
type TCPConfig struct {
	// Incoming accepts TCP connections (the "tcpServer" role).
	Incoming bool
	// Outgoing may open TCP connections (the "tcpClient" role).
	Outgoing bool
	// MaxInboundConnections is the most inbound connections the TCP
	// listener holds in all, whatever their source addresses; at the
	// bound a new connection takes the place of the held one idle longest
	// (no message received or sent for the longest time) among those that
	// carried no traffic within the secure session's idle timeout (5
	// minutes), or is closed when every held one did. Zero is the
	// device's default, tcp.MaxInboundConnections (4, connectedhomeip's
	// CHIP_CONFIG_MAX_ACTIVE_TCP_CONNECTIONS); a negative value is refused
	// by [New]. A bridge that several controllers reach over TCP may raise
	// it.
	MaxInboundConnections int
}

// maxInboundConnections is the listener's total bound t selects: the
// configured one, tcp.MaxInboundConnections for zero.
func (t TCPConfig) maxInboundConnections() int {
	if t.MaxInboundConnections == 0 {
		return tcp.MaxInboundConnections
	}
	return t.MaxInboundConnections
}

// maxPortAssignmentRetries bounds the attempts to find a port free for
// both UDP and TCP when the port is auto-assigned. Mirrors matter.js
// packages/node/src/behavior/system/network/ServerNetworkRuntime.ts:54
// (MAX_PORT_ASSIGNMENT_RETRIES = 10), applied only to an auto-assigned
// port (:165), at 2fc8945be.
const maxPortAssignmentRetries = 10

// tcpListen is the TCP listener's constructor; a test replaces it to make
// a bind fail (as controller/tcp.go's tcpListen).
var tcpListen = tcp.Listen

// retryAddr is the UDP address of the next attempt after a TCP refusal
// (portbind.RetryAddr); a test replaces it to move the pair off the OS's
// port on every platform.
var retryAddr = portbind.RetryAddr

// openTransports binds the UDP socket and, with TCP incoming, the TCP
// listener on the same port. Mirrors matter.js
// ServerNetworkRuntime.ts:211-232: the TCP transport listens on the UDP
// interface's port; when that port is taken for TCP and the port was
// auto-assigned, both sockets are closed and the pair is tried again.
// "Taken" is portbind.Taken: the port in use, and on Windows also a port
// excluded for TCP (WSAEACCES), a divergence recorded in
// notes/parity/by_design.md (#732). After such an exclusion the next
// pair's UDP socket binds a random port of the dynamic range
// (portbind.RetryAddr), and a UDP bind that finds that port taken is an
// attempt too (#784).
//
// The pair binds the family the host offers: a host whose kernel has no
// IPv6 stack binds an IPv4 socket (openUDP), and the TCP listener follows
// it (tcpBindAddr). A divergence from matter.js, which fails on such a
// host — notes/parity/by_design.md (BD-Matter-IPv4OnlyDeployment).
func (b *Bridge) openTransports() (udpListener *udp.Listener, tcpListener *tcp.Listener, err error) {
	if open := b.cfg.OpenListener; open != nil {
		udpListener, err = open()
		return udpListener, nil, err
	}
	preferIPv4 := b.cfg.PreferIPv4
	udpCfg := udp.Config{LocalAddr: b.cfg.Listen, PreferIPv4: preferIPv4, Logger: b.logger}
	if !b.cfg.TCP.Incoming {
		udpListener, err = b.openUDP(&udpCfg, &preferIPv4)
		if err != nil {
			return nil, nil, fmt.Errorf("udp: %w", err)
		}
		return udpListener, nil, nil
	}
	attempts := 1
	if autoAssignedPort(b.cfg.Listen) {
		attempts = maxPortAssignmentRetries
	}
	var refused error // the TCP refusal that moved the pair off the OS's port
	for attempt := 1; ; attempt++ {
		udpListener, err = b.openUDP(&udpCfg, &preferIPv4)
		if err != nil {
			if refused == nil || !portbind.Taken(err) || attempt >= attempts {
				return nil, nil, fmt.Errorf("udp: %w", err)
			}
			b.logger.Info("matter.udp.port_in_use",
				slog.String("listen", udpCfg.LocalAddr),
				slog.Int("attempt", attempt),
				slog.Int("max_attempts", attempts),
				slog.Any("err", err))
			udpCfg.LocalAddr = retryAddr(b.cfg.Listen, refused)
			continue
		}
		port := udpListener.LocalAddr().Port
		tcpListener, err = tcpListen(tcp.Config{
			LocalAddr:  tcpBindAddr(b.cfg.Listen, preferIPv4, port, udpListener.LocalAddr()),
			PreferIPv4: preferIPv4,
			Logger:     b.logger,
			Clock:      b.clk(),

			MaxInboundConnections: b.cfg.TCP.maxInboundConnections(),
		})
		if err == nil {
			return udpListener, tcpListener, nil
		}
		_ = udpListener.Close()
		if !portbind.Taken(err) || attempt >= attempts {
			return nil, nil, fmt.Errorf("tcp: %w", err)
		}
		b.logger.Info("matter.tcp.port_in_use",
			slog.Int("port", port),
			slog.Int("attempt", attempt),
			slog.Int("max_attempts", attempts),
			slog.Any("err", err))
		udpCfg.LocalAddr, refused = retryAddr(b.cfg.Listen, err), nil
		if udpCfg.LocalAddr != b.cfg.Listen {
			refused = err
		}
	}
}

// openUDP binds the UDP socket and falls back to an IPv4-only socket on a
// host whose kernel has no IPv6 stack: the wildcard bind asks for a
// dual-stack socket there, and the kernel refuses it with EAFNOSUPPORT.
// The degraded state is named in the log, and preferIPv4 — the pair's
// effective preference — follows, so the TCP listener binds the same
// family as the socket that was bound.
func (b *Bridge) openUDP(cfg *udp.Config, preferIPv4 *bool) (*udp.Listener, error) {
	l, err := udp.New(*cfg)
	if err == nil || *preferIPv4 || !portbind.NoIPv6(err) {
		return l, err
	}
	ipv6Err := err
	cfg.PreferIPv4 = true
	*preferIPv4 = true
	l, err = udp.New(*cfg)
	if err != nil {
		return nil, err
	}
	b.logger.Warn("matter.transport.ipv6_unavailable",
		slog.String("listen", cfg.LocalAddr),
		slog.String("fallback", "ipv4"),
		slog.Any("err", ipv6Err))
	return l, nil
}

// autoAssignedPort reports whether listen leaves the port to the OS.
func autoAssignedPort(listen string) bool {
	if listen == "" {
		return false
	}
	_, port, err := net.SplitHostPort(listen)
	return err == nil && port == "0"
}

// tcpBindAddr is the TCP bind address beside a UDP socket bound per
// listen: the same host, the UDP socket's port. An empty host in listen
// takes the family of the socket the UDP side bound: a host whose kernel
// has no IPv6 stack binds an IPv4 socket, and an explicit [::] there is
// refused with EAFNOSUPPORT.
func tcpBindAddr(listen string, preferIPv4 bool, port int, bound *net.UDPAddr) string {
	host := ""
	if listen != "" {
		if h, _, err := net.SplitHostPort(listen); err == nil {
			host = h
		}
	}
	if host == "" {
		switch {
		case preferIPv4:
			host = "0.0.0.0"
		case bound != nil && bound.IP.To4() != nil:
			host = "0.0.0.0"
		default:
			host = "::"
		}
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}
