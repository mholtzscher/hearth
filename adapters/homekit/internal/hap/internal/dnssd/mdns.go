package dnssd

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

const (
	mdnsPort         = 5353
	mdnsHopLimit     = 255
	classTopBit      = 1 << 15
	packetBufferSize = 1 << 16
	ipv4Group        = "224.0.0.251"
	ipv6Group        = "ff02::fb"

	// TTLDefault is the default time-to-live for mDNS resource records.
	TTLDefault uint32 = 75 * 6

	// TTLHostname is the default time-to-live for mDNS hostname records.
	TTLHostname uint32 = 120
)

// Query is an mDNS query.
type Query struct {
	msg   *dns.Msg       // The query message
	iface *net.Interface // The network interface to which the message is sent
}

// IfaceName returns the name of the network interface where the request was received.
// If the network interface is unknown, the string "?" is returned.
func (q Query) IfaceName() string {
	if q.iface != nil {
		return q.iface.Name
	}

	return "?"
}

// Response is an mDNS response.
type Response struct {
	msg   *dns.Msg       // The response message
	addr  *net.UDPAddr   // Is nil for multicast response
	iface *net.Interface // The network interface to which the message is sent
}

// Request represents an incoming mDNS message.
type Request struct {
	msg   *dns.Msg       // The message
	from  *net.UDPAddr   // The source addr of the message
	iface *net.Interface // The network interface from which the message was received
}

func (r Request) String() string {
	return fmt.Sprintf("%s@%s\n%v", r.from.IP, r.IfaceName(), r.msg)
}

// Raw returns the raw DNS maessage.
func (r Request) Raw() *dns.Msg {
	return r.msg
}

// From returns the sender address.
func (r Request) From() *net.UDPAddr {
	return r.from
}

// IfaceName returns the name of the network interface where the request was received.
// If the network interface is unknown, the string "?" is returned.
func (r Request) IfaceName() string {
	if r.iface != nil {
		return r.iface.Name
	}

	return "?"
}

// IsLegacyUnicast returns `true` if the request came from a non-5353 port and thus, the resolver is a simple resolver by https://datatracker.ietf.org/doc/html/rfc6762#section-6.7).
// For legacy unicast requests, the response needs to look like a normal unicast DNS response.
func isLegacyUnicastSource(addr *net.UDPAddr) bool {
	return addr != nil && addr.Port != mdnsPort
}

// MDNSConn represents a mDNS connection. It encapsulates an IPv4 and IPv6 UDP connection.
type MDNSConn interface {
	// SendQuery sends a mDNS query.
	SendQuery(q *Query) error

	// SendResponse sends an mDNS response.
	SendResponse(resp *Response) error

	// Read returns a channel which receives mDNS messages
	Read(ctx context.Context) <-chan *Request

	// Clears the connection buffer
	Drain(ctx context.Context)

	// Close closes the connection
	Close()
}

type mdnsConn struct {
	ipv4 *ipv4.PacketConn
	ipv6 *ipv6.PacketConn
	ch   chan *Request
}

// NewMDNSConn returns a new mdns connection.
func NewMDNSConn() (MDNSConn, error) {
	return newMDNSConn()
}

// SendQuery sends a query.
func (c *mdnsConn) SendQuery(q *Query) error {
	return c.sendQuery(q.msg, q.iface)
}

// SendResponse sends a response.
// The message is sent as unicast, if an receiver address is specified in the response.
func (c *mdnsConn) SendResponse(resp *Response) error {
	if resp.addr != nil {
		return c.sendResponseTo(resp.msg, resp.iface, resp.addr)
	}

	return c.sendResponse(resp.msg, resp.iface)
}

// Read returns a channel, which receives mDNS requests.
func (c *mdnsConn) Read(ctx context.Context) <-chan *Request {
	return c.read(ctx)
}

// Drain drains the incoming requests channel.
func (c *mdnsConn) Drain(ctx context.Context) {
	for {
		select {
		case <-c.Read(ctx):
		default:
			return
		}
	}
}

// Close closes the mDNS connection.
func (c *mdnsConn) Close() {
	c.close()
}

func multicastAddr(group string) *net.UDPAddr {
	return &net.UDPAddr{IP: net.ParseIP(group), Port: mdnsPort}
}

func newMDNSConn(ifs ...string) (*mdnsConn, error) {
	conn := &mdnsConn{ch: make(chan *Request)}
	udp4, err4 := net.ListenUDP("udp4", multicastAddr(ipv4Group))
	// Socket options and group membership are best effort per family and interface.
	if err4 == nil {
		conn.ipv4 = ipv4.NewPacketConn(udp4)
		_ = conn.ipv4.SetControlMessage(ipv4.FlagInterface, true)
		_ = conn.ipv4.SetMulticastLoopback(true)
		_ = conn.ipv4.SetTTL(mdnsHopLimit)
		_ = conn.ipv4.SetMulticastTTL(mdnsHopLimit)
		for _, iface := range MulticastInterfaces(ifs...) {
			_ = conn.ipv4.JoinGroup(iface, &net.UDPAddr{IP: net.ParseIP(ipv4Group)})
		}
	}

	udp6, err6 := net.ListenUDP("udp6", multicastAddr(ipv6Group))
	if err6 == nil {
		conn.ipv6 = ipv6.NewPacketConn(udp6)
		_ = conn.ipv6.SetControlMessage(ipv6.FlagInterface, true)
		_ = conn.ipv6.SetMulticastLoopback(true)
		_ = conn.ipv6.SetHopLimit(mdnsHopLimit)
		_ = conn.ipv6.SetMulticastHopLimit(mdnsHopLimit)
		for _, iface := range MulticastInterfaces(ifs...) {
			_ = conn.ipv6.JoinGroup(iface, &net.UDPAddr{IP: net.ParseIP(ipv6Group)})
		}
	}
	if err4 != nil && err6 != nil {
		return nil, fmt.Errorf("failed setting up UDP server: %w", err4)
	}
	return conn, nil
}

func (c *mdnsConn) close() {
	if c.ipv4 != nil {
		_ = c.ipv4.Close()
	}

	if c.ipv6 != nil {
		_ = c.ipv6.Close()
	}
}

func (c *mdnsConn) read(ctx context.Context) <-chan *Request {
	c.readInto(ctx, c.ch)
	return c.ch
}

func (c *mdnsConn) readInto(ctx context.Context, ch chan *Request) {
	// Windows may not supply a control message. Fall back to the source
	// network for IPv4 and the address zone for IPv6.
	if c.ipv4 != nil {
		go readPackets(
			ctx,
			ch,
			c.ipv4.ReadFrom,
			func(cm *ipv4.ControlMessage, addr *net.UDPAddr) (*net.Interface, error) {
				if cm != nil {
					return net.InterfaceByIndex(cm.IfIndex)
				}
				return getInterfaceByIP(addr.IP)
			},
		)
	}
	if c.ipv6 != nil {
		go readPackets(
			ctx,
			ch,
			c.ipv6.ReadFrom,
			func(cm *ipv6.ControlMessage, addr *net.UDPAddr) (*net.Interface, error) {
				if cm != nil {
					return net.InterfaceByIndex(cm.IfIndex)
				}
				return net.InterfaceByName(addr.Zone)
			},
		)
	}
}

func readPackets[C any](ctx context.Context, ch chan<- *Request,
	readFrom func([]byte) (int, *C, net.Addr, error),
	interfaceFor func(*C, *net.UDPAddr) (*net.Interface, error),
) {
	buf := make([]byte, packetBufferSize)
	for ctx.Err() != context.Canceled {
		n, cm, from, err := readFrom(buf)
		if err != nil {
			continue
		}
		addr, ok := from.(*net.UDPAddr)
		if !ok {
			continue
		}
		iface, err := interfaceFor(cm, addr)
		if err != nil || n <= 0 {
			continue
		}
		m := new(dns.Msg)
		if m.Unpack(buf) == nil && !shouldIgnore(m) {
			ch <- &Request{m, addr, iface}
		}
	}
}

func (c *mdnsConn) sendQuery(m *dns.Msg, iface *net.Interface) error {
	sanitizeQuery(m)

	return c.writeMsg(m, iface)
}

func (c *mdnsConn) sendResponse(m *dns.Msg, iface *net.Interface) error {
	sanitizeResponse(m)

	return c.writeMsg(m, iface)
}

func (c *mdnsConn) sendResponseTo(m *dns.Msg, iface *net.Interface, addr *net.UDPAddr) error {
	// Don't sanitize legacy unicast responses.
	if !isLegacyUnicastSource(addr) {
		sanitizeResponse(m)
	}

	return c.writeMsgTo(m, iface, addr)
}

func (c *mdnsConn) writeMsg(m *dns.Msg, iface *net.Interface) error {
	var err error
	if c.ipv4 != nil {
		err = c.writeMsgTo(m, iface, multicastAddr(ipv4Group))
	}

	if c.ipv6 != nil {
		err = c.writeMsgTo(m, iface, multicastAddr(ipv6Group))
	}

	return err
}

func (c *mdnsConn) writeMsgTo(m *dns.Msg, iface *net.Interface, addr *net.UDPAddr) error {
	// Don't sanitize legacy unicast responses.
	if !isLegacyUnicastSource(addr) {
		sanitizeMsg(m)
	}

	isIPv4 := addr.IP.To4() != nil
	if (isIPv4 && c.ipv4 == nil) || (!isIPv4 && c.ipv6 == nil) {
		return nil
	}
	// Only socket write failures propagate to the caller.
	if out, err := m.Pack(); err == nil {
		return c.writePacket(out, iface, addr)
	}
	return nil
}

func (c *mdnsConn) writePacket(out []byte, iface *net.Interface, addr *net.UDPAddr) error {
	if addr.IP.To4() != nil {
		var ctrl *ipv4.ControlMessage
		if iface != nil {
			ctrl = &ipv4.ControlMessage{IfIndex: iface.Index}
		}
		_ = c.ipv4.PacketConn.SetWriteDeadline(time.Now().Add(time.Second))
		_, err := c.ipv4.WriteTo(out, ctrl, addr)
		return err
	}
	var ctrl *ipv6.ControlMessage
	if iface != nil {
		ctrl = &ipv6.ControlMessage{IfIndex: iface.Index}
	}
	_ = c.ipv6.PacketConn.SetWriteDeadline(time.Now().Add(time.Second))
	_, err := c.ipv6.WriteTo(out, ctrl, addr)
	return err
}

func shouldIgnore(m *dns.Msg) bool {
	if m.Opcode != 0 {
		return true
	}

	if m.Rcode != 0 {
		return true
	}

	return false
}

func sanitizeResponse(m *dns.Msg) {
	if len(m.Question) > 0 {
		m.Question = nil
	}

	m.Response = true
	m.Authoritative = true
	m.Truncated = false
}

func sanitizeQuery(m *dns.Msg) {
	m.Response = false
	m.Authoritative = false
}

func sanitizeMsg(m *dns.Msg) {
	m.Opcode = 0
	m.RecursionDesired = false
	m.Zero = false
	m.AuthenticatedData = false
	m.CheckingDisabled = false
	m.Rcode = 0
}

// Sets the Top Bit of rrclass for all answer records (except PTR) to trigger a cache flush in the receivers.
func setAnswerCacheFlushBit(msg *dns.Msg) {
	// From RFC6762
	//    The most significant bit of the rrclass for a record in the Answer
	//    Section of a response message is the Multicast DNS cache-flush bit
	//    and is discussed in more detail below in Section 10.2, "Announcements
	//    to Flush Outdated Cache Entries".
	for _, a := range msg.Answer {
		switch a.(type) {
		case *dns.PTR:
			continue
		default:
			a.Header().Class |= classTopBit
		}
	}
}

// Sets the Top Bit of class to indicate the unicast responses are preferred for this question.
func setQuestionUnicast(q *dns.Question) {
	q.Qclass |= classTopBit
}

// Returns true if q requires unicast responses.
func isUnicastQuestion(q dns.Question) bool {
	// From RFC6762
	// 18.12.  Repurposing of Top Bit of qclass in Question Section
	//
	//    In the Question Section of a Multicast DNS query, the top bit of the
	//    qclass field is used to indicate that unicast responses are preferred
	//    for this particular question.  (See Section 5.4.)
	return q.Qclass&classTopBit != 0
}

func getInterfaceByIP(ip net.IP) (*net.Interface, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}

	for _, iface := range interfaces {
		// check interface running flag
		if iface.Flags&net.FlagRunning != 0 {
			addrs, _ := iface.Addrs()
			for _, addr := range addrs {
				if ipnet, ok := addr.(*net.IPNet); ok && ipnet.Contains(ip) {
					return &iface, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("could not find interface by %v", ip)
}
