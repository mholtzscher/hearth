package dnssd

import (
	"context"
	"net"

	"github.com/vishvananda/netlink"
)

// linkSubscribe subscribes to network interface updates (Ethernet cable is plugged in) via the netlink API.
// For simplicity reasons, all network interfaces are re-announced, when network interfaces change.
func (r *responder) linkSubscribe(ctx context.Context) {
	done := make(chan struct{})
	defer close(done)

	ch := make(chan netlink.LinkUpdate, 1)
	if err := netlink.LinkSubscribe(ch, done); err != nil {
		return
	}

	for {
		select {
		case update := <-ch:
			iface, err := net.InterfaceByIndex(int(update.Index))
			if err != nil {
				continue
			}

			if isInterfaceUpAndRunning(iface) {
				_, _ = iface.Addrs()
			}

			r.mutex.Lock()
			r.announce(services(r.managed))
			r.mutex.Unlock()
		case <-ctx.Done():
			return
		}
	}
}

func isInterfaceUpAndRunning(iface *net.Interface) bool {
	return iface.Flags&net.FlagUp == net.FlagUp && iface.Flags&net.FlagRunning == net.FlagRunning
}
