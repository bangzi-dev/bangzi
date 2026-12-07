package checker

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

type icmpChecker struct{}

type icmpOptions struct {
	// PacketSize is the echo payload length in bytes.
	PacketSize int `json:"packetSize"`
}

const (
	defaultPacketSize = 32
	maxPacketSize     = 1400
)

func payloadSize(requested int) int {
	if requested <= 0 {
		return defaultPacketSize
	}
	if requested > maxPacketSize {
		return maxPacketSize
	}
	return requested
}

func (icmpChecker) Check(ctx context.Context, req Request) Result {
	start := time.Now()
	ctx, cancel := withTimeout(ctx, req)
	defer cancel()

	var opts icmpOptions
	if err := decodeOptions(req.Options, &opts); err != nil {
		return failNow(start, "icmp: invalid options: %v", err)
	}

	host := req.Address
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	addr, err := net.ResolveIPAddr("ip", host)
	if err != nil {
		return failNow(start, "icmp: cannot resolve %q: %v", req.Address, err)
	}
	if addr.IP.To4() == nil {
		return failNow(start, "icmp: %s resolves to IPv6-only address %s; only IPv4 ping is supported", req.Address, addr.IP)
	}

	conn, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		return failNow(start, "icmp: cannot open an unprivileged ICMP socket: %v; on Linux widen net.ipv4.ping_group_range to include this process's group", err)
	}
	defer conn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	seq := rand.IntN(1 << 16)
	payload := make([]byte, payloadSize(opts.PacketSize))
	// The payload only has to be distinguishable; a fixed prefix keeps a
	// reply recognisable in a packet capture.
	copy(payload, fmt.Sprintf("bangzi-%d", time.Now().UnixNano()))
	// The kernel rewrites the identifier on unprivileged sockets, so replies are matched by sequence only.
	msg := icmp.Message{
		Type: ipv4.ICMPTypeEcho,
		Code: 0,
		Body: &icmp.Echo{ID: os.Getpid() & 0xffff, Seq: seq, Data: payload},
	}
	encoded, err := msg.Marshal(nil)
	if err != nil {
		return failNow(start, "icmp: cannot encode echo request: %v", err)
	}
	if _, err := conn.WriteTo(encoded, &net.UDPAddr{IP: addr.IP}); err != nil {
		if isTimeout(ctx, err) {
			return failNow(start, "icmp: %s", timeoutMessage(req))
		}
		return failNow(start, "icmp: sending echo request to %s failed: %v", addr.IP, err)
	}

	buf := make([]byte, 1500)
	for {
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			if isTimeout(ctx, err) {
				return failNow(start, "icmp: %s", timeoutMessage(req))
			}
			return failNow(start, "icmp: reading echo reply from %s failed: %v", addr.IP, err)
		}
		reply, err := icmp.ParseMessage(ipv4.ICMPTypeEchoReply.Protocol(), buf[:n])
		if err != nil {
			continue
		}
		echo, ok := reply.Body.(*icmp.Echo)
		if reply.Type == ipv4.ICMPTypeEchoReply && ok && echo.Seq == seq {
			return success(start, time.Since(start), nil)
		}
		if ctx.Err() != nil {
			return failNow(start, "icmp: %s", timeoutMessage(req))
		}
	}
}
