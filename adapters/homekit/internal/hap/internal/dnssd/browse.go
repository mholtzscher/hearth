package dnssd

import (
	"context"
	"net"
	"slices"

	"github.com/miekg/dns"
)

// BrowseEntry represents a discovered service instance.
type BrowseEntry struct {
	IPs       []net.IP
	Host      string
	Port      int
	IfaceName string
	Name      string
	Type      string
	Domain    string
	Text      map[string]string
}

// AddFunc is called when a service instance was found.
type AddFunc func(BrowseEntry)

// RmvFunc is called when a service instance disappeared.
type RmvFunc func(BrowseEntry)

// LookupType browses for service instances with a specified service type.
func LookupType(ctx context.Context, service string, add AddFunc, rmv RmvFunc) error {
	conn, err := newMDNSConn()
	if err != nil {
		return err
	}
	defer conn.close()

	return lookupType(ctx, service, conn, add, rmv)
}

// EscapedServiceInstanceName returns the fully qualified name with special characters escaped.
func (e BrowseEntry) EscapedServiceInstanceName() string {
	srv := Service{Name: e.Name, Type: e.Type, Domain: e.Domain}
	return srv.EscapedServiceInstanceName()
}

// ServiceInstanceName returns the fully qualified name without escaping special characters.
func (e BrowseEntry) ServiceInstanceName() string {
	srv := Service{Name: e.Name, Type: e.Type, Domain: e.Domain}
	return srv.ServiceInstanceName()
}

func lookupType(ctx context.Context, service string, conn MDNSConn, add AddFunc, rmv RmvFunc) error {
	var cache = NewCache()

	m := new(dns.Msg)
	m.Question = []dns.Question{
		dns.Question{
			Name:   service,
			Qtype:  dns.TypePTR,
			Qclass: dns.ClassINET,
		},
	}
	// TODO include known answers which current ttl is more than half of the correct ttl (see TFC6772 7.1: Known-Answer Supression)
	// m.Answer = ...
	// m.Authoritive = false // because our answers are *believes*

	readCtx, readCancel := context.WithCancel(ctx)
	defer readCancel()

	ch := conn.Read(readCtx)

	qs := make(chan *Query)
	go func() {
		for _, iface := range MulticastInterfaces() {
			q := &Query{msg: m, iface: iface}
			qs <- q
		}
	}()

	var entries []BrowseEntry
	for {
		select {
		case q := <-qs:
			// A failed send on one interface does not end browsing on the others.
			_ = conn.SendQuery(q)
		case req := <-ch:
			cache.UpdateFrom(req)
			entries = updateBrowseEntries(entries, cache.Services(), service, add, rmv)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func updateBrowseEntries(
	entries []BrowseEntry,
	services []*Service,
	service string,
	add AddFunc,
	rmv RmvFunc,
) []BrowseEntry {
	for _, srv := range services {
		if srv.ServiceName() != service {
			continue
		}
		for ifaceName, ips := range srv.ifaceIPs {
			if slices.ContainsFunc(entries, func(e BrowseEntry) bool {
				return e.Name == srv.Name && e.IfaceName == ifaceName
			}) {
				continue
			}
			e := BrowseEntry{
				IPs:       ips,
				Host:      srv.Host,
				Port:      srv.Port,
				IfaceName: ifaceName,
				Name:      srv.Name,
				Type:      srv.Type,
				Domain:    srv.Domain,
				Text:      srv.Text,
			}
			entries = append(entries, e)
			add(e)
		}
	}

	return slices.DeleteFunc(entries, func(e BrowseEntry) bool {
		if slices.ContainsFunc(services, func(srv *Service) bool {
			return srv.ServiceInstanceName() == e.ServiceInstanceName()
		}) {
			return false
		}
		rmv(e)
		return true
	})
}
