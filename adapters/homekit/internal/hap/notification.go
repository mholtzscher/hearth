// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/accessory"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

func (s *Server) sendNotification(a *accessory.A, c *characteristic.C, req *http.Request) error {
	pl := struct {
		Cs []characteristicData `json:"characteristics"`
	}{
		Cs: []characteristicData{
			{
				Aid:   a.ID,
				Iid:   c.ID,
				Value: &characteristic.V{Value: c.Value()},
			},
		},
	}

	plb, err := json.Marshal(pl)
	if err != nil {
		return err
	}

	body := bytes.NewBuffer(plb)

	// Use http.Response to send the notification as an http message.
	resp := new(http.Response)
	resp.Status = "200 OK"
	resp.StatusCode = http.StatusOK
	resp.ProtoMajor = 1
	resp.ProtoMinor = 0
	resp.Body = io.NopCloser(body)
	resp.ContentLength = int64(body.Len())
	resp.Header = map[string][]string{}
	resp.Header.Set("Content-Type", HTTPContentTypeHAPJSON)

	// http.Response.Write derives the protocol from the version numbers.
	var buffer bytes.Buffer
	if err = resp.Write(&buffer); err != nil {
		return err
	}
	b := bytes.Replace(buffer.Bytes(), []byte("HTTP/1.0"), []byte("EVENT/1.0"), 1)

	for addr, conn := range s.conns() {
		if req != nil && req.RemoteAddr == addr {
			// Don't send notification to the client
			// who updated the value.
			continue
		}

		// Check which connection has events enabled.
		if c.HasEventsEnabled(addr) {
			// One failed write must not interrupt delivery to other subscribers.
			_, _ = conn.Write(b)
		}
	}

	return nil
}
