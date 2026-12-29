// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 The go-fabric Authors.

package node

import (
	"fmt"
	"log/slog"

	groupsdef "thingfabric.dev/go-fabric/cluster/spec/groups"
	"thingfabric.dev/go-fabric/endpoint"
	"thingfabric.dev/go-fabric/groups"
	"thingfabric.dev/go-fabric/internal/portbind"
	"thingfabric.dev/go-fabric/transport/udp"
)

// *udp.Listener is the transport group messages leave through.
var _ groups.MulticastTransport = (*UDPListener)(nil)

// groupSendAddr is the bind address of the socket group messages are sent
// from: any IPv6 address, an ephemeral port. Group messages are IPv6
// multicast and carry no answer, so the source port is nobody's concern.
const groupSendAddr = "[::]:0"

// startGroupSender opens the socket the node's group messages leave
// through and hands it to the group state, so [Node.Groups]'s
// [groups.Manager.Sender] can send — the UDP interface matter.js
// GroupSession.create opens its channel on (packages/protocol/src/session/
// GroupSession.ts:194-204 at 2fc8945be). matter.js sends from its
// operational socket; the bridge keeps that socket to itself, so the node
// sends from one of its own.
//
// Group messages are IPv6 multicast, so a deployment that declared itself
// IPv4-only ([Network].PreferIPv4) and a host whose kernel has no IPv6
// stack have no group transport at all: the sender answers
// [groups.ErrNoInterface] and the node runs. Only a socket that failed for
// another reason — the port taken, a permission — is returned for
// [Node.Start]'s [ErrStartIncomplete] when the served topology assembles a
// Groups server, whose group commands then reach no group (owner decision
// 2026-12-07). Called by Start with the lifecycle slot held, after the
// bridge started.
func (n *Node) startGroupSender() error {
	if n.cfg.Network.PreferIPv4 {
		// The deployment is IPv4-only: the operational socket the group
		// messages arrive on is an IPv4 one, so no group message could be
		// received either.
		n.logger.Warn("matter.groups.no_group_transport",
			slog.String("reason", "the deployment is IPv4-only"))
		return nil
	}
	addr := groupSendAddr
	if n.groupSendAddr != "" {
		addr = n.groupSendAddr
	}
	l, err := udp.New(udp.Config{LocalAddr: addr, Logger: n.logger})
	if err != nil {
		n.logger.Warn("matter.groups.send_socket", slog.Any("err", err))
		if portbind.NoIPv6(err) {
			// The host has no IPv6 stack: no group traffic exists on that
			// network at all, so the sender answers groups.ErrNoInterface.
			n.logger.Warn("matter.groups.no_group_transport",
				slog.String("reason", "the host has no IPv6 stack"))
			return nil
		}
		if !n.servesGroups() {
			return nil
		}
		return fmt.Errorf("node: the group send socket, with a Groups server assembled: %w", err)
	}
	n.groupTx = l
	n.groups.SetTransport(l)
	return nil
}

// servesGroups reports whether the topology the bridge serves assembles a
// Groups server on any endpoint.
func (n *Node) servesGroups() bool {
	topo := n.br.Topology()
	if topo == nil {
		return false
	}
	for _, ep := range topo.Endpoints {
		for _, srv := range endpoint.ClusterServers(ep) {
			if srv != nil && srv.MatterDescribe().ID == groupsdef.ClusterID {
				return true
			}
		}
	}
	return false
}

// stopGroupSender detaches and closes the group send socket. Called by
// Stop with the lifecycle slot held.
func (n *Node) stopGroupSender() {
	if n.groupTx == nil {
		return
	}
	n.groups.SetTransport(nil)
	_ = n.groupTx.Close()
	n.groupTx = nil
}
