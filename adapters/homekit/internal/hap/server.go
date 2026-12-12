// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"math"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi"
	"github.com/go-chi/chi/middleware"
	"github.com/xiam/to"
	godiacritics "gopkg.in/Regis24GmbH/go-diacritics.v2"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/accessory"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/internal/dnssd"
)

// A Server handles incoming HTTP requests for an accessory.
// The server uses dnssd to announce the accessory on the local network.
type Server struct {
	// Pin specifies the pincode used to pair
	// with the accessory.
	Pin string

	// Addr specifies the tcp address for the server
	// to listen to in form of "host:port".
	// If empty, a random port is used.
	Addr string

	// Ifaces specifies at which interface the
	// associated dnssd service is announced.
	Ifaces []string

	// Ready is called once after the listener and mDNS advertisement are set up.
	// It must not block. ListenAndServe returning without this callback means
	// startup failed. Configure it before calling ListenAndServe.
	Ready func()

	MfiCompliant bool   // default false
	Protocol     string // default "1.0"
	SetupID      string
	Key          KeyPair // public and private key (generated and stored on disk)

	st *storer        // stores data
	ss *http.Server   // http server
	a  *accessory.A   // main accessory
	as []*accessory.A // bridged accessories

	version uint16 // version of accessory content – relates to configHash
	uuid    string // internal identifier (generated and stored on disk)

	port int // listen port (can be different than in Addr)
	ln   *net.TCPListener

	// for dnssd stuff
	responder    dnssd.Responder
	handle       dnssd.ServiceHandle
	newResponder func() (dnssd.Responder, error) // test seam

	mux         *sync.Mutex
	sess        map[string]any
	connections map[string]*conn
}

// A ServeMux lets you attach handlers to http url paths.
type ServeMux interface {
	// Handle registers the handler for the given pattern.
	Handle(pattern string, handler http.Handler)
	// HandleFuncs registers the handler function for the given pattern.
	HandleFunc(pattern string, handler http.HandlerFunc)
	// Mount attaches another http.Handler along ./pattern/*
	Mount(pattern string, handler http.Handler)
}

// NewServer returns a new server given a store (to persist data) and accessories.
// If more than one accessory is added to the server, *a* acts as a bridge.
func NewServer(store Store, a *accessory.A, as ...*accessory.A) (*Server, error) {
	r := chi.NewRouter()

	st := &storer{store}
	if err := migrate(st); err != nil {
		return nil, err
	}

	s := &Server{
		st:          st,
		a:           a,
		as:          as,
		mux:         &sync.Mutex{},
		sess:        make(map[string]any),
		connections: make(map[string]*conn),
	}
	s.ss = &http.Server{ // #nosec G112 -- HAP controllers keep event subscriptions open across long idle periods.
		Handler:   r,
		ConnState: s.connStateEvent,
	}

	// Load the stored uuid or generate a new one.
	if s.uuid == "" {
		uuid, err := s.st.Get("uuid")
		if err != nil {
			uuid = []byte(mac48Address(randHex()))
			if err = s.st.Set("uuid", uuid); err != nil {
				return nil, err
			}
		}

		s.uuid = string(uuid)
	}

	// Load the stored version or set to 1.
	if s.version == 0 {
		b, err := s.st.Get("version")
		if err == nil {
			s.version = uint16(to.Uint64(string(b)) & math.MaxUint16)
		} else {
			s.version = 1
		}
	}

	arr := []*accessory.A{a}
	arr = append(arr, as...)
	if err := s.add(arr); err != nil {
		return nil, err
	}

	// Group handlers for tlv8 and json encoded content.
	r.Group(func(r chi.Router) {
		r.Use(middleware.SetHeader("Content-Type", HTTPContentTypePairingTLV8))
		r.Post("/pair-setup", s.pairSetup)
		r.Post("/pair-verify", s.pairVerify)
		r.Post("/identify", s.identify)
		r.Post("/pairings", s.pairings)
	})

	// The json encoded content is encrypted. The encryption keys
	// are stored in a session. The de-/encryption is done by a Conn.
	r.Group(func(r chi.Router) {
		r.Use(middleware.SetHeader("Content-Type", HTTPContentTypeHAPJSON))
		r.Get("/accessories", s.getAccessories)
		r.Get("/characteristics", s.getCharacteristics)
		r.Put("/characteristics", s.putCharacteristics)
		r.Put("/prepare", s.prepareCharacteristics)
	})

	return s, nil
}

// ServeMux returns the http handler.
func (s *Server) ServeMux() ServeMux {
	router, ok := s.ss.Handler.(*chi.Mux)
	if !ok {
		panic("unexpected HAP router")
	}
	return router
}

// IsAuthorized returns true if the provided
// request is authorized to access accessory data.
func (s *Server) IsAuthorized(request *http.Request) bool {
	ss, _ := s.getSession(request.RemoteAddr)
	return ss != nil
}

func (s *Server) TimedWrite(request *http.Request) *TimedWrite {
	if ss, _ := s.getSession(request.RemoteAddr); ss != nil {
		return ss.twr
	}

	return nil
}

func (s *Server) SetTimedWrite(ttl, pid uint64, request *http.Request) {
	if ss, _ := s.getSession(request.RemoteAddr); ss != nil {
		t := time.Now().Add(time.Duration(ttl) * time.Millisecond) // #nosec G115 -- Preserve TTL wraparound.
		ss.twr = &TimedWrite{t, pid}
	}
}

func (s *Server) DelTimedWrite(request *http.Request) {
	if ss, _ := s.getSession(request.RemoteAddr); ss != nil {
		ss.twr = nil
	}
}

// IsPaired returns true if the server is paired with a client (iOS).
func (s *Server) IsPaired() bool {
	return len(s.st.Pairings()) > 0
}

// ListenAndServe starts the server.
func (s *Server) ListenAndServe(ctx context.Context) error {
	err := s.prepare()
	if err != nil {
		return err
	}

	return s.listenAndServe(ctx)
}

func (s *Server) listenAndServe(ctx context.Context) error {
	// Listen with a tcp socket on a given addr/port.
	var lc net.ListenConfig
	tcpLn, err := lc.Listen(ctx, "tcp", s.Addr)
	if err != nil {
		return err
	}
	defer func() { _ = tcpLn.Close() }()
	tcp, ok := tcpLn.(*net.TCPListener)
	if !ok {
		return errors.New("expected a TCP listener")
	}
	ln := &listener{tcp}
	s.ln = tcp
	addr, ok := tcp.Addr().(*net.TCPAddr)
	if !ok {
		return errors.New("expected a TCP address")
	}
	s.port = addr.Port
	if err = s.registerService(); err != nil {
		return err
	}
	dnsCtx, dnsCancel := context.WithCancel(ctx)
	defer dnsCancel()

	dnsReady := make(chan struct{})
	dnsStop := make(chan struct{})
	var dnsErr error
	go func() {
		dnsErr = s.responder.RespondReady(dnsCtx, func() { close(dnsReady) })
		close(dnsStop)
	}()

	select {
	case <-dnsReady:
	case <-dnsStop:
		return fmt.Errorf("dnssd: %w", dnsErr)
	case <-ctx.Done():
		<-dnsStop
		return ctx.Err()
	}

	serverStop := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
		case <-dnsStop:
		case <-serverStop:
			return
		}
		_ = s.ss.Close()
		_ = ln.Close()
	}()

	if ctx.Err() == nil && s.Ready != nil {
		s.Ready()
	}
	err = s.ss.Serve(ln)
	close(serverStop)
	dnsCancel()
	<-shutdownDone
	<-dnsStop

	if ctx.Err() == nil && dnsErr != nil && !errors.Is(dnsErr, context.Canceled) {
		return fmt.Errorf("dnssd: %w", dnsErr)
	}
	return err
}

func (s *Server) registerService() error {
	service, err := s.service()
	if err != nil {
		return fmt.Errorf("dnssd: %w", err)
	}

	// Announce the server using dnssd.
	newResponder := s.newResponder
	if newResponder == nil {
		newResponder = dnssd.NewResponder
	}
	resp, err := newResponder()
	if err != nil {
		return fmt.Errorf("dnssd: %w", err)
	}
	s.responder = resp

	h, err := resp.Add(service)
	if err != nil {
		resp.Close()
		return err
	}
	s.handle = h

	return nil
}

func (s *Server) add(as []*accessory.A) error {
	aid := uint64(1)
	for _, a := range as {
		if a.Name() == "" {
			return errors.New("invalid accessory name")
		}

		if a.ID == 0 {
			a.ID = aid
			aid++
		}

		if err := s.addServices(a); err != nil {
			return err
		}
	}

	// The server keeps track of previously published accessories.
	// If the accessory changed (added service or characteristics)
	// from last time, we have to update the version flag.
	var oldHash, newHash []byte

	if b, err := s.st.Get("configHash"); err == nil && len(b) > 0 {
		oldHash = b
	}
	newHash = configHash(as)
	if !reflect.DeepEqual(oldHash, newHash) {
		s.version++
		if err := s.st.Set("version", []byte(strconv.FormatUint(uint64(s.version), 10))); err != nil {
			return fmt.Errorf("save configuration version: %w", err)
		}
		if err := s.st.Set("configHash", newHash); err != nil {
			return fmt.Errorf("save configuration hash: %w", err)
		}
	}

	return nil
}

func (s *Server) addServices(a *accessory.A) error {
	iids := map[uint64]struct{}{}
	var iid uint64 = 1
	for _, service := range a.Ss {
		if service.ID == 0 {
			service.ID = iid
			iid++
		}

		if _, alreadyExists := iids[service.ID]; alreadyExists {
			return fmt.Errorf("service id %d already exists (%s)", service.ID, a.Name())
		}
		iids[service.ID] = struct{}{}

		for _, c := range service.Cs {
			if c.ID == 0 {
				c.ID = iid
				iid++
			}

			if _, alreadyExists := iids[c.ID]; alreadyExists {
				return fmt.Errorf("characteristic id %d already exists (%s)", c.ID, a.Name())
			}

			iids[c.ID] = struct{}{}

			s.onUpdate(a, c)
		}
	}
	return nil
}

func (s *Server) onUpdate(a *accessory.A, c *characteristic.C) {
	if c.Type == characteristic.TypeIdentify {
		c.OnCValueUpdate(func(_ *characteristic.C, value, _ any, req *http.Request) {
			if identify, ok := value.(bool); ok && identify && a.IdentifyFunc != nil {
				a.IdentifyFunc(req)
			}
		})
		return
	}
	c.OnCValueUpdate(func(c *characteristic.C, _, _ any, req *http.Request) {
		_ = s.sendNotification(a, c, req)
	})
}

func (s *Server) prepare() error {
	if allZero(s.Key.Public) || allZero(s.Key.Private) {
		if err := s.loadKeyPair(); err != nil {
			return err
		}
	}

	if s.Pin == "" {
		s.Pin = "00102003" // default pincode
	}

	if s.Protocol == "" {
		s.Protocol = "1.0"
	}

	const pinLength = 8
	if len(s.Pin) != pinLength {
		return fmt.Errorf("invald pin length %d", len(s.Pin))
	}
	switch s.Pin {
	case "00000000", "11111111", "22222222", "33333333", "44444444", "55555555",
		"66666666", "77777777", "88888888", "99999999", "12345678", "87654321":
		return errors.New("insecure pin")
	}

	return nil
}

func (s *Server) loadKeyPair() error {
	keypair, err := s.st.KeyPair()
	if err == nil {
		s.Key = keypair
		return nil
	}
	keypair, err = generateKeyPair()
	if err != nil {
		return fmt.Errorf("generating keypair failed: %w", err)
	}
	s.Key = keypair
	if err = s.st.SaveKeyPair(keypair); err != nil {
		return fmt.Errorf("saving keypair failed: %w", err)
	}
	return nil
}

func (s *Server) connStateEvent(c net.Conn, event http.ConnState) {
	if event != http.StateNew && event != http.StateClosed {
		return
	}
	addr := c.RemoteAddr().String()
	s.mux.Lock()
	defer s.mux.Unlock()
	delete(s.sess, addr)
	if event == http.StateNew {
		if client, ok := c.(*conn); ok {
			s.connections[addr] = client
		}
	} else if s.connections[addr] == c {
		delete(s.connections, addr)
	}
}

func (s *Server) getConn(addr string) *conn {
	s.mux.Lock()
	defer s.mux.Unlock()
	return s.connections[addr]
}

func (s *Server) conns() map[string]*conn {
	s.mux.Lock()
	defer s.mux.Unlock()
	return maps.Clone(s.connections)
}

func (s *Server) getSession(addr string) (*session, error) {
	s.mux.Lock()
	defer s.mux.Unlock()

	if v, found := s.sess[addr]; found {
		if s, ok := v.(*session); ok {
			return s, nil
		}
		return nil, fmt.Errorf("unexpected session %T", v)
	}

	return nil, fmt.Errorf("no session for %s", addr)
}

func (s *Server) getPairVerifySession(addr string) (*pairVerifySession, error) {
	s.mux.Lock()
	defer s.mux.Unlock()

	if v, found := s.sess[addr]; found {
		if s, ok := v.(*pairVerifySession); ok {
			return s, nil
		}
		return nil, fmt.Errorf("unexpected session %T", v)
	}

	return nil, fmt.Errorf("no session for %s", addr)
}

func (s *Server) getPairSetupSession(addr string) (*pairSetupSession, error) {
	s.mux.Lock()
	defer s.mux.Unlock()

	if v, found := s.sess[addr]; found {
		if s, ok := v.(*pairSetupSession); ok {
			return s, nil
		}
		return nil, fmt.Errorf("unexpected session %T", v)
	}

	return nil, fmt.Errorf("no session for %s", addr)
}

func (s *Server) setSession(addr string, v any) {
	s.mux.Lock()
	s.sess[addr] = v
	s.mux.Unlock()
}

func (s *Server) sessions() map[string]any {
	s.mux.Lock()
	defer s.mux.Unlock()
	return maps.Clone(s.sess)
}

func (s *Server) savePairing(p Pairing) error {
	err := s.st.SavePairing(p)
	if err != nil {
		return err
	}

	s.updateTxtRecords()
	return nil
}

func (s *Server) deletePairing(p Pairing) error {
	err := s.st.DeletePairing(p.Name)
	if err != nil {
		return err
	}

	s.updateTxtRecords()
	return nil
}

func (s *Server) deleteAllPairings() {
	for _, p := range s.st.Pairings() {
		_ = s.st.DeletePairing(p.Name)
	}
	s.updateTxtRecords()
}

func (s *Server) pairedWithAdmin() bool {
	for _, p := range s.st.Pairings() {
		if p.Permission == PermissionAdmin {
			return true
		}
	}

	return false
}

func (s *Server) txtRecords() map[string]string {
	return map[string]string{
		"pv": s.Protocol,
		"id": s.uuid,
		"c#": strconv.FormatUint(uint64(s.version), 10),
		"s#": "1",
		"sf": strconv.FormatInt(to.Int64(!s.IsPaired()), 10),
		"ff": strconv.FormatInt(to.Int64(s.MfiCompliant), 10),
		"md": s.a.Name(),
		"ci": strconv.FormatUint(uint64(s.a.Type), 10),
		"sh": s.setupHash(),
	}
}

func (s *Server) setupHash() string {
	hashvalue := fmt.Sprintf("%s%s", s.SetupID, s.uuid)
	sum := sha512.Sum512([]byte(hashvalue))
	// use only first 4 bytes
	code := []byte{sum[0], sum[1], sum[2], sum[3]}
	encoded := base64.StdEncoding.EncodeToString(code)
	return encoded
}

func (s *Server) updateTxtRecords() {
	if s.handle != nil {
		s.handle.UpdateText(s.txtRecords(), s.responder)
	}
}

func (s *Server) service() (dnssd.Service, error) {
	// 2016-03-14(brutella): Replace whitespaces (" ") from service name
	// with underscores ("_")to fix invalid http host header field value
	// produces by iOS.
	//
	// [Radar] http://openradar.appspot.com/radar?id=4931940373233664
	stripped := strings.ReplaceAll(s.a.Info.Name.Value(), " ", "_")
	cfg := dnssd.Config{
		Name:   normalize(stripped),
		Type:   "_hap._tcp",
		Domain: "local",
		Host:   strings.ReplaceAll(s.uuid, ":", ""), // use the id (without the colons) to get unique hostnames
		Text:   s.txtRecords(),
		Port:   s.port,
		Ifaces: s.Ifaces,
	}

	return dnssd.NewService(cfg)
}

func (s *Server) fmtPin() string {
	runes := bytes.Runes([]byte(s.Pin))
	first := string(runes[:3])
	second := string(runes[3:5])
	third := string(runes[5:])
	return first + "-" + second + "-" + third
}

func normalize(str string) string {
	return godiacritics.Normalize(str)
}

func allZero(s []byte) bool {
	for _, v := range s {
		if v != 0 {
			return false
		}
	}
	return true
}
