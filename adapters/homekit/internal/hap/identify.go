// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import "net/http"

func (srv *Server) identify(res http.ResponseWriter, req *http.Request) {
	if srv.IsPaired() {
		_ = JSONError(res, JSONStatusInsufficientPrivileges)
		return
	}

	if srv.a.IdentifyFunc != nil {
		srv.a.IdentifyFunc(req)
	}

	res.WriteHeader(http.StatusNoContent)
}
