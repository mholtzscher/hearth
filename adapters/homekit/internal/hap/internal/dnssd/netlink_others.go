//go:build !linux

package dnssd

import "context"

// Link subscriptions are only supported on Linux.
func (r *responder) linkSubscribe(context.Context) {}
