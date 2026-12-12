// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"encoding/json"
	"net/http"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/accessory"
)

func (srv *Server) getAccessories(res http.ResponseWriter, req *http.Request) {
	if !srv.IsAuthorized(req) {
		_ = JSONError(res, JSONStatusInsufficientPrivileges)
		return
	}

	var as []*accessory.A
	as = append(as, srv.a)
	as = append(as, srv.as...)

	p := struct {
		Accessories []*accessory.A `json:"accessories"`
	}{as}

	// Preserve the initial read pass: marshaling invokes characteristic value callbacks.
	_, _ = json.Marshal(p)
	_ = JSONOK(res, p)
}
