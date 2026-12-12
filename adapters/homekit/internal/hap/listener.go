// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"net"
)

type listener struct {
	*net.TCPListener
}

func (ln *listener) Accept() (net.Conn, error) {
	c, err := ln.AcceptTCP()
	if err != nil {
		return nil, err
	}
	_ = c.SetKeepAlive(false)
	return newConn(c), nil
}
