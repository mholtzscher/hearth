package dnssd

import (
	"bytes"
	"context"
	"math/rand/v2"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/miekg/dns"
)

const (
	probeInterval    = 250 * time.Millisecond
	probeCount       = 3
	maxProbeAttempts = 100
)

// mDNS delays are uniformly distributed in whole milliseconds.
func jitter(window time.Duration) time.Duration {
	ms := rand.Int64N(window.Milliseconds()) //nolint:gosec // mDNS jitter is not security sensitive.
	return time.Duration(ms) * time.Millisecond
}

// ProbeService probes for the hostname and service instance name of srv.
// If err == nil, the returned service is verified to be unique on the local network.
func ProbeService(ctx context.Context, srv Service) (Service, error) {
	conn, err := newMDNSConn(srv.Ifaces...)

	if err != nil {
		return srv, err
	}

	defer conn.close()

	// After one minute of probing, if the Multicast DNS responder has been
	// unable to find any unused name, it should log an error (RFC6762 9)
	probeCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	// When ready to send its Multicast DNS probe packet(s) the host should
	// first wait for a short random delay time, uniformly distributed in
	// the range 0-250 ms. (RFC6762 8.1)
	time.Sleep(jitter(probeInterval))

	return probeService(probeCtx, conn, srv, probeInterval, false)
}

func ReprobeService(ctx context.Context, srv Service) (Service, error) {
	conn, err := newMDNSConn(srv.Ifaces...)

	if err != nil {
		return srv, err
	}

	defer conn.close()
	return probeService(ctx, conn, srv, probeInterval, true)
}

func probeService(
	ctx context.Context,
	conn MDNSConn,
	srv Service,
	delay time.Duration,
	probeOnce bool,
) (Service, error) {
	candidate := srv.Copy()
	prevConflict := probeConflict{}

	// Keep track of the number of conflicts
	numHostConflicts := 0
	numNameConflicts := 0

	for range maxProbeAttempts {
		conflict, err := probe(ctx, conn, *candidate)
		if err != nil {
			return Service{}, err
		}

		if conflict.hasNone() {
			return *candidate, nil
		}

		candidate = candidate.Copy()

		if conflict.hostname && (prevConflict.hostname || probeOnce) {
			numHostConflicts++
			candidate.Host = incrementHostname(candidate.Host, numHostConflicts+1)
			conflict.hostname = false
		}

		if conflict.serviceName && (prevConflict.serviceName || probeOnce) {
			numNameConflicts++
			candidate.Name = incrementServiceName(candidate.Name, numNameConflicts+1)
			conflict.serviceName = false
		}

		prevConflict = conflict

		if conflict.hasAny() {
			// If the host finds that its own data is lexicographically earlier,
			// then it defers to the winning host by waiting one second,
			// and then begins probing for this record again. (RFC6762 8.2)
			delay = 1 * time.Second
		}

		time.Sleep(delay)
	}

	return Service{}, nil
}

func probe(ctx context.Context, conn MDNSConn, service Service) (probeConflict, error) {
	var conflict probeConflict
	var queries []*Query
	for _, iface := range service.Interfaces() {
		queries = append(queries, probeQuery(service, iface))
	}

	readCtx, readCancel := context.WithCancel(ctx)
	defer readCancel()

	// Multicast DNS responses received *before* the first probe packet is sent
	// MUST be silently ignored. (RFC6762 8.1)
	conn.Drain(readCtx)
	ch := conn.Read(readCtx)

	queryTime := time.After(1 * time.Millisecond)
	queriesCount := 1

	for {
		select {
		case rsp := <-ch:
			if rsp.iface == nil {
				continue
			}

			conflict.observe(rsp, &service)
		case <-ctx.Done():
			return conflict, ctx.Err()
		case <-queryTime:
			if conflict.hasAny() || queriesCount > probeCount {
				return conflict, nil
			}

			queriesCount++
			for _, q := range queries {
				// Continue probing all interfaces even when a send fails.
				_ = conn.SendQuery(q)
			}
			queryTime = time.After(probeInterval)
		}
	}
}

func (pr *probeConflict) observe(rsp *Request, service *Service) {
	reqAs, reqAAAAs, reqSRVs := splitRecords(filterRecords(rsp, service))

	as := A(*service, rsp.iface)
	aaaas := AAAA(*service, rsp.iface)

	if len(reqAs) > 0 && len(as) > 0 && areDenyingAs(reqAs, as) {
		pr.hostname = true
	}

	if len(reqAAAAs) > 0 && len(aaaas) > 0 && areDenyingAAAAs(reqAAAAs, aaaas) {
		pr.hostname = true
	}

	// If the service instance name is already taken from another host,
	// we have a service instance name conflict
	pr.serviceName = len(reqSRVs) > 0
}

func probeQuery(service Service, iface *net.Interface) *Query {
	msg := new(dns.Msg)

	instanceQ := dns.Question{
		Name:   service.EscapedServiceInstanceName(),
		Qtype:  dns.TypeANY,
		Qclass: dns.ClassINET,
	}

	hostQ := dns.Question{
		Name:   service.Hostname(),
		Qtype:  dns.TypeANY,
		Qclass: dns.ClassINET,
	}

	setQuestionUnicast(&instanceQ)
	setQuestionUnicast(&hostQ)

	msg.Question = []dns.Question{instanceQ, hostQ}

	srv := SRV(service)
	as := A(service, iface)
	aaaas := AAAA(service, iface)

	var authority = []dns.RR{srv}
	for _, a := range as {
		authority = append(authority, a)
	}
	for _, aaaa := range aaaas {
		authority = append(authority, aaaa)
	}
	msg.Ns = authority

	return &Query{msg: msg, iface: iface}
}

type probeConflict struct {
	hostname    bool
	serviceName bool
}

func (pr *probeConflict) hasNone() bool {
	return !pr.hostname && !pr.serviceName
}

func (pr *probeConflict) hasAny() bool {
	return pr.hostname || pr.serviceName
}

func isDenyingA(this *dns.A, that *dns.A) bool {
	return strings.EqualFold(this.Hdr.Name, that.Hdr.Name) &&
		(!isValidRR(this) || bytes.Compare(this.A.To4(), that.A.To4()) > 0)
}

// isDenyingAAAA returns true if this denies that.
func isDenyingAAAA(this *dns.AAAA, that *dns.AAAA) bool {
	return strings.EqualFold(this.Hdr.Name, that.Hdr.Name) &&
		(!isValidRR(this) || bytes.Compare(this.AAAA.To16(), that.AAAA.To16()) > 0)
}

// areDenyingAs returns true if this and that are denying each other.
func areDenyingAs(this []*dns.A, that []*dns.A) bool {
	if len(this) != len(that) {
		return true
	}

	sort.Sort(byAIP(this))
	sort.Sort(byAIP(that))

	for i, ti := range this {
		ta := that[i]
		if isDenyingA(ti, ta) {
			return true
		}
	}

	return false
}

func areDenyingAAAAs(this []*dns.AAAA, that []*dns.AAAA) bool {
	if len(this) != len(that) {
		return true
	}

	sort.Sort(byAAAAIP(this))
	sort.Sort(byAAAAIP(that))

	for i, ti := range this {
		ta := that[i]
		if isDenyingAAAA(ti, ta) {
			return true
		}
	}

	return false
}

type byAIP []*dns.A

func (a byAIP) Len() int      { return len(a) }
func (a byAIP) Swap(i, j int) { a[i], a[j] = a[j], a[i] }
func (a byAIP) Less(i, j int) bool {
	return strings.Compare(a[i].A.To4().String(), a[j].A.To4().String()) == -1
}

type byAAAAIP []*dns.AAAA

func (a byAAAAIP) Len() int      { return len(a) }
func (a byAAAAIP) Swap(i, j int) { a[i], a[j] = a[j], a[i] }
func (a byAAAAIP) Less(i, j int) bool {
	return strings.Compare(a[i].AAAA.To16().String(), a[j].AAAA.To16().String()) == -1
}

func isValidRR(rr dns.RR) bool {
	switch r := rr.(type) {
	case *dns.A:
		return !net.IPv4zero.Equal(r.A)
	case *dns.AAAA:
		return !net.IPv6zero.Equal(r.AAAA)
	case *dns.SRV:
		return len(r.Target) > 0 && r.Port != 0
	default:
	}

	return true
}
