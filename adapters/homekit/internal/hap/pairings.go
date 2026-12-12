// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"net/http"
	"reflect"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/tlv8"
)

type pairingPayload struct {
	Identifier string `tlv8:"1"`
	PublicKey  []byte `tlv8:"3"`
	Permission byte   `tlv8:"11"`
}

type pairingRequest struct {
	Method     byte   `tlv8:"0"`
	Identifier string `tlv8:"1"`
	PublicKey  []byte `tlv8:"3,optional"`
	Permission byte   `tlv8:"11,optional"`
	State      byte   `tlv8:"6"`
}

func (srv *Server) pairings(res http.ResponseWriter, req *http.Request) {
	if !srv.IsAuthorized(req) {
		_ = JSONError(res, JSONStatusInsufficientPrivileges)
		return
	}

	ss, err := srv.getSession(req.RemoteAddr)
	if err != nil {
		res.WriteHeader(http.StatusInternalServerError)
		_ = tlv8Error(res, M2, TlvErrorUnknown)
		return
	}

	var d pairingRequest

	if err = tlv8.UnmarshalReader(req.Body, &d); err != nil {
		res.WriteHeader(http.StatusBadRequest)
		_ = tlv8Error(res, M2, TlvErrorUnknown)
		return
	}

	switch d.Method {
	case MethodAddPairing, MethodDeletePairing:
		if ss.Pairing.Permission != PermissionAdmin {
			_ = tlv8Error(res, M2, TlvErrorAuthentication)
			return
		}
		if d.Method == MethodAddPairing {
			srv.addController(res, d)
		} else {
			srv.removeController(res, d.Identifier)
		}
	case MethodListPairings:
		ps := srv.st.Pairings()
		resp := make([]pairingPayload, len(ps))
		for i, p := range ps {
			resp[i] = pairingPayload{
				Identifier: p.Name,
				PublicKey:  p.PublicKey,
				Permission: p.Permission,
			}
		}
		_ = tlv8OK(res, resp)
	}
}

func (srv *Server) addController(res http.ResponseWriter, d pairingRequest) {
	p, err := srv.st.Pairing(d.Identifier)
	if err != nil {
		p = Pairing{
			Name:       d.Identifier,
			PublicKey:  d.PublicKey,
			Permission: d.Permission,
		}
	} else {
		if !reflect.DeepEqual(p.PublicKey, d.PublicKey) {
			_ = tlv8Error(res, M2, TlvErrorUnknown)
			return
		}
		// Update permission
		p.Permission = d.Permission
	}

	err = srv.savePairing(p)
	if err != nil {
		_ = tlv8Error(res, M2, TlvErrorUnknown)
		return
	}

	resp := struct {
		State byte `tlv8:"6"`
	}{
		State: M2,
	}
	_ = tlv8OK(res, resp)
}

func (srv *Server) removeController(res http.ResponseWriter, identifier string) {
	p, err := srv.st.Pairing(identifier)
	if err != nil {
		_ = tlv8Error(res, M2, TlvErrorUnknown)
		return
	}

	if err = srv.deletePairing(p); err != nil {
		_ = tlv8Error(res, M2, TlvErrorUnknown)
		return
	}

	resp := struct {
		State byte `tlv8:"6"`
	}{
		State: M2,
	}
	_ = tlv8OK(res, resp)

	// If no admin controller is paired anymore,
	// close all connections and delete all pairings
	if !srv.pairedWithAdmin() {
		for _, conn := range srv.conns() {
			_ = conn.Close()
		}
		srv.deleteAllPairings()
	}

	// Close connection of deleted controller
	for addr, conn := range srv.conns() {
		ss, sessionErr := srv.getSession(addr)
		if sessionErr != nil {
			continue
		}
		if ss.Pairing.Name == p.Name {
			_ = conn.Close()
		}
	}
}
