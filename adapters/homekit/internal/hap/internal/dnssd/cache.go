package dnssd

import (
	"net"
	"sort"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// Cache stores services in memory.
type Cache struct {
	services map[string]*Service
}

// NewCache returns a new in-memory cache.
func NewCache() *Cache {
	return &Cache{
		services: make(map[string]*Service),
	}
}

// Services returns a list of stored services.
func (c *Cache) Services() []*Service {
	tmp := []*Service{}
	for _, s := range c.services {
		tmp = append(tmp, s)
	}
	return tmp
}

// UpdateFrom updates the cache from resource records in msg.
// TODO consider the cache-flush bit to make records as to be deleted in one second
func (c *Cache) UpdateFrom(req *Request) ([]*Service, []*Service) {
	answers := filterRecords(req, nil)
	sort.Sort(byType(answers))

	var adds []*Service
	for _, answer := range answers {
		switch rr := answer.(type) {
		case *dns.PTR:
			c.refresh(rr.Ptr, rr.Hdr.Ttl, &adds)
		case *dns.SRV:
			if entry := c.refresh(rr.Hdr.Name, rr.Hdr.Ttl, &adds); entry != nil {
				entry.SetHostname(rr.Target)
				entry.Port = int(rr.Port)
			}
		case *dns.A:
			c.addIP(rr.Hdr.Name, rr.A, req.iface)
		case *dns.AAAA:
			c.addIP(rr.Hdr.Name, rr.AAAA, req.iface)
		case *dns.TXT:
			if entry, ok := c.services[rr.Hdr.Name]; ok {
				entry.Text = make(map[string]string)
				for _, txt := range rr.Txt {
					if key, value, found := strings.Cut(txt, "="); found {
						entry.Text[key] = value
					}
				}
				entry.TTL = time.Duration(rr.Hdr.Ttl) * time.Second
				entry.expiration = time.Now().Add(entry.TTL)
			}
		}
	}
	return adds, c.removeExpired()
}

func (c *Cache) refresh(name string, seconds uint32, adds *[]*Service) *Service {
	entry, ok := c.services[name]
	if !ok {
		if seconds == 0 {
			return nil
		}
		entry = newService(name)
		*adds = append(*adds, entry)
		c.services[entry.EscapedServiceInstanceName()] = entry
	}
	entry.TTL = time.Duration(seconds) * time.Second
	entry.expiration = time.Now().Add(entry.TTL)
	return entry
}

func (c *Cache) addIP(host string, ip net.IP, iface *net.Interface) {
	for _, entry := range c.services {
		if entry.Hostname() == host {
			entry.addIP(ip, iface)
		}
	}
}

func (c *Cache) removeExpired() []*Service {
	var outdated []*Service
	var services = c.services
	for key, srv := range services {
		if time.Now().After(srv.expiration) {
			outdated = append(outdated, srv)
			delete(c.services, key)
		}
	}

	return outdated
}

type byType []dns.RR

func (a byType) Len() int      { return len(a) }
func (a byType) Swap(i, j int) { a[i], a[j] = a[j], a[i] }
func (a byType) Less(i, _ int) bool {
	// Sort in the following order
	// 1. SRV or PTR
	// 2. Anything else
	switch a[i].(type) {
	case *dns.SRV:
		return true
	case *dns.PTR:
		return true
	}

	return false
}

// filterRecords returns
// - A and AAAA records for the same hostname as in defined by the service
// - SRV records related to the same service instance name.
func filterRecords(req *Request, service *Service) []dns.RR {
	if req.iface != nil && service != nil && len(service.Ifaces) > 0 {
		if !service.IsVisibleAtInterface(req.iface.Name) {
			// Ignore records if the request coming from an ignored interface.
			return []dns.RR{}
		}
	}

	var all []dns.RR
	all = append(all, req.msg.Answer...)
	all = append(all, req.msg.Ns...)
	all = append(all, req.msg.Extra...)

	if service == nil {
		return all
	}

	var answers []dns.RR
	for _, answer := range all {
		if matchesService(answer, service) {
			answers = append(answers, answer)
		}
	}
	return answers
}

func matchesService(answer dns.RR, service *Service) bool {
	switch rr := answer.(type) {
	case *dns.SRV:
		return rr.Target != service.Hostname() && rr.Hdr.Name == service.EscapedServiceInstanceName()
	case *dns.A:
		return rr.Hdr.Name == service.Hostname() && !service.HasIPOnAnyInterface(rr.A.To4())
	case *dns.AAAA:
		return rr.Hdr.Name == service.Hostname() && !service.HasIPOnAnyInterface(rr.AAAA.To16())
	default:
		return true
	}
}
