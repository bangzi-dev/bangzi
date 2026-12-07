package checker

import (
	"context"
	"net"
	"time"
)

type tcpChecker struct{}

func (tcpChecker) Check(ctx context.Context, req Request) Result {
	start := time.Now()
	ctx, cancel := withTimeout(ctx, req)
	defer cancel()

	conn, err := net.DialTimeout("tcp", req.Address, timeoutOf(req))
	if err != nil {
		if isTimeout(ctx, err) {
			return failNow(start, "tcp: %s", timeoutMessage(req))
		}
		return failNow(start, "tcp connect to %s failed: %v", req.Address, err)
	}
	_ = conn.Close()
	return success(start, time.Since(start), nil)
}
