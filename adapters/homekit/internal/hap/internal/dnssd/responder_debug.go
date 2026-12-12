package dnssd

import (
	"context"
)

func (r *responder) Debug(ctx context.Context, fn ReadFunc) {
	readCtx, readCancel := context.WithCancel(ctx)
	defer readCancel()

	ch := r.conn.Read(readCtx)

	for {
		select {
		case req := <-ch:
			fn(req)
		case <-ctx.Done():
			return
		}
	}
}
