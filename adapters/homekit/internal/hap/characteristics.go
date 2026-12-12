// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/xiam/to"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/accessory"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

type characteristicData struct {
	Aid   uint64            `json:"aid"`
	Iid   uint64            `json:"iid"`
	Value *characteristic.V `json:"value,omitempty"`

	// optional values
	Type        *string  `json:"type,omitempty"`
	Permissions []string `json:"perms,omitempty"`
	Status      *int     `json:"status,omitempty"`
	Events      *bool    `json:"ev,omitempty"`
	Format      *string  `json:"format,omitempty"`
	Unit        *string  `json:"unit,omitempty"`
	MinValue    any      `json:"minValue,omitempty"`
	MaxValue    any      `json:"maxValue,omitempty"`
	MinStep     any      `json:"minStep,omitempty"`
	MaxLen      *int     `json:"maxLen,omitempty"`
	ValidValues []int    `json:"valid-values,omitempty"`
	ValidRange  []int    `json:"valid-values-range,omitempty"`
}

type putCharacteristicData struct {
	Aid uint64 `json:"aid"`
	Iid uint64 `json:"iid"`

	Value  any   `json:"value,omitempty"`
	Status *int  `json:"status,omitempty"`
	Events *bool `json:"ev,omitempty"`

	Remote   *bool `json:"remote,omitempty"`
	Response *bool `json:"r,omitempty"`

	valuePresent bool
}

func (d *putCharacteristicData) UnmarshalJSON(data []byte) error {
	type alias putCharacteristicData
	aux := struct {
		*alias

		Value json.RawMessage `json:"value"`
	}{alias: (*alias)(d)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	d.valuePresent = len(aux.Value) != 0
	if d.valuePresent {
		return json.Unmarshal(aux.Value, &d.Value)
	}
	return nil
}

func (srv *Server) getCharacteristics(res http.ResponseWriter, req *http.Request) {
	if !srv.IsAuthorized(req) {
		_ = JSONError(res, JSONStatusInsufficientPrivileges)
		return
	}

	// id=1.4,1.5
	v := req.FormValue("id")
	if len(v) == 0 {
		_ = JSONError(res, JSONStatusInvalidValueInRequest)
		return
	}

	meta := req.FormValue("meta") == "1"
	perms := req.FormValue("perms") == "1"
	typ := req.FormValue("type") == "1"
	ev := req.FormValue("ev") == "1"

	arr := []*characteristicData{}
	failed := false
	for str := range strings.SplitSeq(v, ",") {
		aid, iid, ok := strings.Cut(str, ".")
		if !ok || strings.Contains(iid, ".") {
			continue
		}
		cdata := &characteristicData{
			Aid: to.Uint64(aid),
			Iid: to.Uint64(iid),
		}
		arr = append(arr, cdata)

		c := srv.findC(cdata.Aid, cdata.Iid)
		if c == nil {
			failed = true
			status := JSONStatusServiceCommunicationFailure
			cdata.Status = &status
			continue
		}

		cdata.readValue(c, req, meta)
		if cdata.Status != nil {
			failed = true
		}

		// Should the response include the events flag?
		if ev {
			enabled := c.HasEventsEnabled(req.RemoteAddr)
			cdata.Events = &enabled
		}

		if perms {
			cdata.Permissions = c.Permissions
		}

		if typ {
			cdata.Type = &c.Type
		}
	}

	writeCharacteristicReads(res, arr, failed)
}

func writeCharacteristicReads(res http.ResponseWriter, arr []*characteristicData, failed bool) {
	resp := struct {
		Characteristics []*characteristicData `json:"characteristics"`
	}{arr}

	// Preserve the initial marshal pass for callback-provided values.
	_, _ = json.Marshal(resp)

	if failed {
		// when there's an error somewhere, "status: 0" must now be explicit
		noError := 0
		for _, c := range arr {
			if c.Status == nil {
				c.Status = &noError
			}
		}

		_ = JSONMultiStatus(res, resp)
	} else {
		_ = JSONOK(res, resp)
	}
}

func (srv *Server) putCharacteristics(res http.ResponseWriter, req *http.Request) {
	if !srv.IsAuthorized(req) {
		_ = JSONError(res, JSONStatusInsufficientPrivileges)
		return
	}

	data := struct {
		Cs  []putCharacteristicData `json:"characteristics"`
		Pid uint64                  `json:"pid"`
	}{}

	err := json.NewDecoder(req.Body).Decode(&data)
	if err != nil {
		_ = JSONError(res, JSONStatusInvalidValueInRequest)
		return
	}

	timedWr := srv.TimedWrite(req)

	arr := []*putCharacteristicData{}
	for _, d := range data.Cs {
		c := srv.findC(d.Aid, d.Iid)

		cdata := &putCharacteristicData{
			Aid: d.Aid,
			Iid: d.Iid,
		}

		if c == nil {
			status := JSONStatusServiceCommunicationFailure
			cdata.Status = &status
			arr = append(arr, cdata)
			continue
		}

		d.applyWrite(cdata, c, req, timedWr, data.Pid)
		if d.Events != nil {
			if !c.IsObservable() {
				// Keep both response entries for unsupported notifications.
				status := JSONStatusNotificationNotSupported
				cdata.Status = &status
				arr = append(arr, cdata)
			} else {
				c.SetEvent(req.RemoteAddr, *d.Events)
			}
		}

		if cdata.Status != nil || cdata.Value != nil {
			arr = append(arr, cdata)
		}
	}

	srv.DelTimedWrite(req)

	if len(arr) == 0 {
		res.WriteHeader(http.StatusNoContent)
		return
	}

	resp := struct {
		Characteristics []*putCharacteristicData `json:"characteristics"`
	}{arr}

	// Preserve the initial marshal pass for callback-provided values.
	_, _ = json.Marshal(resp)
	_ = JSONMultiStatus(res, resp)
}

func (srv *Server) findC(aid, iid uint64) *characteristic.C {
	var as []*accessory.A
	as = append(as, srv.a)
	as = append(as, srv.as...)

	for _, a := range as {
		if a.ID == aid {
			for _, s := range a.Ss {
				for _, c := range s.Cs {
					if c.ID == iid {
						return c
					}
				}
			}
		}
	}

	return nil
}

func (srv *Server) prepareCharacteristics(res http.ResponseWriter, req *http.Request) {
	if !srv.IsAuthorized(req) {
		_ = JSONError(res, JSONStatusInsufficientPrivileges)
		return
	}

	data := struct {
		TTL uint64 `json:"ttl"`
		Pid uint64 `json:"pid"`
	}{}

	err := json.NewDecoder(req.Body).Decode(&data)
	if err != nil || data.TTL == 0 || data.Pid == 0 {
		_ = JSONError(res, JSONStatusInvalidValueInRequest)
		return
	}

	srv.SetTimedWrite(data.TTL, data.Pid, req)

	resp := struct {
		Status int `json:"status"`
	}{0}
	_ = JSONOK(res, resp)
}

func (d *characteristicData) readValue(c *characteristic.C, req *http.Request, meta bool) {
	value, status := c.ValueRequest(req)
	if status != 0 {
		d.Status = &status
	} else {
		d.Value = &characteristic.V{Value: value}
	}
	if !meta {
		return
	}
	d.Format = &c.Format
	d.Unit = &c.Unit
	d.MinValue = c.MinVal
	d.MaxValue = c.MaxVal
	d.MinStep = c.StepVal
	if c.MaxLen > 0 {
		d.MaxLen = &c.MaxLen
	}
	d.ValidValues = c.ValidVals
	d.ValidRange = c.ValidRange
}

func (d *putCharacteristicData) writeValue(
	c *characteristic.C,
	req *http.Request,
	timed *TimedWrite,
	pid uint64,
) (any, int) {
	// HAP 6.7.2.4 requires an unexpired prepare request with the same transaction ID.
	if c.RequiresTimedWrite() && (timed == nil || time.Now().After(timed.deadline) || pid != timed.pid) {
		return nil, JSONStatusInvalidValueInRequest
	}
	return c.SetValueRequest(d.Value, req)
}

func (d *putCharacteristicData) applyWrite(
	result *putCharacteristicData,
	c *characteristic.C,
	req *http.Request,
	timed *TimedWrite,
	pid uint64,
) {
	if d.Value == nil && (!d.valuePresent || c.ManagedSetValueRequestFunc == nil) {
		return
	}
	value, status := d.writeValue(c, req, timed, pid)
	if status != 0 {
		result.Status = &status
	}
	if (d.Response != nil || c.IsWriteResponse()) && value != nil {
		result.Value = value
		if c.IsWriteResponse() {
			result.Status = &status
		}
	}
}
