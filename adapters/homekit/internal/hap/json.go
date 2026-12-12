// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"encoding/json"
	"net/http"
)

const jsonChunkSize = 2048

// JSONOK sends an HTTP 200 (ok) response.
func JSONOK(res http.ResponseWriter, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}

	res.WriteHeader(http.StatusOK)
	wr := NewChunkedWriter(res, jsonChunkSize)
	_, err = wr.Write(b)
	return err
}

// JSONMultiStatus sends an HTTP 207 (multi status) response.
func JSONMultiStatus(res http.ResponseWriter, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}

	res.WriteHeader(http.StatusMultiStatus)
	wr := NewChunkedWriter(res, jsonChunkSize)
	_, err = wr.Write(b)
	return err
}

// JSONError sends an HTTP 400 (bad request) response including the status in the body.
func JSONError(res http.ResponseWriter, status int) error {
	resp := struct {
		Status int `json:"status"`
	}{
		Status: status,
	}

	b, err := json.Marshal(resp)
	if err != nil {
		return err
	}

	res.WriteHeader(http.StatusBadRequest)
	_, err = res.Write(b)
	return err
}
