// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/accessory"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/service"
)

func TestConfigHash(t *testing.T) {
	t.Parallel()

	st := NewMemStore()
	// NewServer assigns identifiers and attaches callbacks, so rebuild the graph each time.
	version := func(on, extraSwitch bool) uint16 {
		t.Helper()

		a := accessory.NewOutlet(accessory.Info{Name: "ABC"})
		a.Outlet.On.SetValue(on)
		if extraSwitch {
			a.AddS(service.NewSwitch().S)
		}

		s, err := NewServer(st, a.A)
		if err != nil {
			t.Fatal(err)
		}

		return s.version
	}

	initial := version(false, false)
	if got := version(false, false); got != initial {
		t.Fatalf("unchanged graph: version %d, want %d", got, initial)
	}

	if got := version(true, false); got != initial {
		t.Fatalf("value change: version %d, want %d", got, initial)
	}

	if got := version(true, true); got != initial+1 {
		t.Fatalf("added switch: version %d, want %d", got, initial+1)
	}
}

func TestIdentify(t *testing.T) {
	t.Parallel()

	a := accessory.New(accessory.Info{Name: "ABC"}, accessory.TypeOutlet)

	s, err := NewServer(NewMemStore(), a)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/identify", nil)
	w := httptest.NewRecorder()

	s.setSession(req.RemoteAddr, &session{})

	var identified bool
	a.IdentifyFunc = func(r *http.Request) {
		if is, want := r, req; is != want {
			t.Fatalf("%v != %v", is, want)
		}
		identified = true
	}

	s.identify(w, req)
	if is, want := w.Code, http.StatusNoContent; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := identified, true; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestSetValueRequestSuccess(t *testing.T) {
	t.Parallel()

	a := accessory.NewOutlet(accessory.Info{Name: "ABC"})

	s, err := NewServer(NewMemStore(), a.A)
	if err != nil {
		t.Fatal(err)
	}

	body := fmt.Sprintf("{\"characteristics\":[{\"aid\":%d,\"iid\":%d,\"value\":true}]}", a.ID, a.Outlet.On.ID)
	req := httptest.NewRequest(http.MethodPut, "/characteristics", bytes.NewBufferString(body))
	w := httptest.NewRecorder()

	s.setSession(req.RemoteAddr, &session{})

	var setValueRequestFunc, onValueUpdateFunc bool
	a.Outlet.On.SetValueRequestFunc = func(v any, _ *http.Request) (any, int) {
		if is, want := v, true; is != want {
			t.Fatalf("%v != %v", is, want)
		}
		setValueRequestFunc = true

		return v, 0
	}

	a.Outlet.On.OnValueUpdate(func(current, old bool, _ *http.Request) {
		if is, want := current, true; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		if is, want := old, false; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		onValueUpdateFunc = true
	})

	s.ss.Handler.ServeHTTP(w, req)
	if is, want := w.Code, http.StatusNoContent; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := setValueRequestFunc, true; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := onValueUpdateFunc, true; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := a.Outlet.On.Value(), true; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestWriteResponseCharacteristic(t *testing.T) {
	t.Parallel()

	a := accessory.NewOutlet(accessory.Info{Name: "ABC"})
	c := characteristic.NewString("18")
	c.Permissions = []string{
		characteristic.PermissionRead,
		characteristic.PermissionWrite,
		characteristic.PermissionWriteResponse,
	}
	a.Outlet.AddC(c.C)

	s, err := NewServer(NewMemStore(), a.A)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("put", func(t *testing.T) {
		t.Parallel()

		body := fmt.Sprintf(
			"{\"characteristics\":[{\"aid\":%d,\"iid\":%d,\"value\":\"ABC\",\"r\":true}],\"pid\":0}",
			a.ID,
			c.ID,
		)
		req := httptest.NewRequest(http.MethodPut, "/characteristics", bytes.NewBufferString(body))
		w := httptest.NewRecorder()

		s.setSession(req.RemoteAddr, &session{})

		setValueRequestFunc := false
		c.SetValueRequestFunc = func(v any, _ *http.Request) (any, int) {
			if is, want := v, "ABC"; is != want {
				t.Fatalf("%v != %v", is, want)
			}
			setValueRequestFunc = true

			return "DEF", 0
		}

		s.ss.Handler.ServeHTTP(w, req)
		if is, want := w.Code, http.StatusMultiStatus; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		if is, want := setValueRequestFunc, true; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		body = fmt.Sprintf("{\"characteristics\":[{\"aid\":%d,\"iid\":%d,\"value\":\"DEF\",\"status\":0}]}", a.ID, c.ID)
		if is, want := w.Body.String(), body; is != want {
			t.Fatalf("%v != %v", is, want)
		}
	})
}

//nolint:paralleltest,tparallel // The put phase requires prepare to finish on the same session.
func TestPrepareValueRequest(t *testing.T) {
	t.Parallel()

	a := accessory.NewOutlet(accessory.Info{Name: "ABC"})
	a.Outlet.On.Permissions = append(a.Outlet.On.Permissions, characteristic.PermissionTimedWrite)

	s, err := NewServer(NewMemStore(), a.A)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("prepare", func(t *testing.T) {
		prepareTimedWrite(t, s)
	})

	t.Run("put", func(t *testing.T) {
		body := fmt.Sprintf(
			"{\"characteristics\":[{\"aid\":%d,\"iid\":%d,\"value\":true}],\"pid\":123456789}",
			a.ID,
			a.Outlet.On.ID,
		)
		req := httptest.NewRequest(http.MethodPut, "/characteristics", bytes.NewBufferString(body))
		w := httptest.NewRecorder()

		var setValueRequestFunc, onValueUpdateFunc bool
		a.Outlet.On.SetValueRequestFunc = func(v any, _ *http.Request) (any, int) {
			if is, want := v, true; is != want {
				t.Fatalf("%v != %v", is, want)
			}
			setValueRequestFunc = true

			return v, 0
		}

		a.Outlet.On.OnValueUpdate(func(current, old bool, _ *http.Request) {
			if is, want := current, true; is != want {
				t.Fatalf("%v != %v", is, want)
			}

			if is, want := old, false; is != want {
				t.Fatalf("%v != %v", is, want)
			}

			onValueUpdateFunc = true
		})

		s.ss.Handler.ServeHTTP(w, req)
		if is, want := w.Code, http.StatusNoContent; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		if is, want := setValueRequestFunc, true; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		if is, want := onValueUpdateFunc, true; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		if is, want := a.Outlet.On.Value(), true; is != want {
			t.Fatalf("%v != %v", is, want)
		}
	})
}

func prepareTimedWrite(t *testing.T, s *Server) {
	t.Helper()

	prepareBody := `{"ttl":500,"pid":123456789}`
	prepareReq := httptest.NewRequest(http.MethodPut, "/prepare", bytes.NewBufferString(prepareBody))
	s.setSession(prepareReq.RemoteAddr, &session{})

	prepared := httptest.NewRecorder()

	s.ss.Handler.ServeHTTP(prepared, prepareReq)
	if is, want := prepared.Code, http.StatusOK; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := prepared.Body.String(), "{\"status\":0}"; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestSetValueRequestFailure(t *testing.T) {
	t.Parallel()

	a := accessory.NewOutlet(accessory.Info{Name: "ABC"})

	s, err := NewServer(NewMemStore(), a.A)
	if err != nil {
		t.Fatal(err)
	}

	body := fmt.Sprintf("{\"characteristics\":[{\"aid\":%d,\"iid\":%d,\"value\":true}]}", a.ID, a.Outlet.On.ID)
	req := httptest.NewRequest(http.MethodPut, "/characteristics", bytes.NewBufferString(body))
	w := httptest.NewRecorder()

	s.setSession(req.RemoteAddr, &session{})

	a.Outlet.On.SetValueRequestFunc = func(any, *http.Request) (any, int) {
		return nil, JSONStatusResourceBusy
	}

	s.ss.Handler.ServeHTTP(w, req)
	if is, want := w.Code, http.StatusMultiStatus; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	body = fmt.Sprintf("{\"characteristics\":[{\"aid\":%d,\"iid\":%d,\"status\":-70403}]}", a.ID, a.Outlet.On.ID)
	if is, want := w.Body.String(), body; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := a.Outlet.On.Value(), false; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestGetProgrammableSwitchEvent(t *testing.T) {
	t.Parallel()

	a := accessory.New(accessory.Info{Name: "ABC"}, accessory.TypeProgrammableSwitch)
	s := service.NewStatelessProgrammableSwitch()
	c := s.ProgrammableSwitchEvent
	a.AddS(s.S)
	srv, err := NewServer(NewMemStore(), a)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/characteristics?id=%d.%d", a.ID, c.ID), nil)
	w := httptest.NewRecorder()

	srv.setSession(req.RemoteAddr, &session{})
	srv.ss.Handler.ServeHTTP(w, req)
	if is, want := w.Code, http.StatusOK; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	body := fmt.Sprintf("{\"characteristics\":[{\"aid\":%d,\"iid\":%d,\"value\":null}]}", a.ID, c.ID)
	if is, want := w.Body.String(), body; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestGetValueRequestPartialFailure(t *testing.T) {
	t.Parallel()

	a := accessory.NewOutlet(accessory.Info{Name: "ABC"})
	sw1 := a.Outlet.On
	sw2 := characteristic.NewOn()
	a.Outlet.AddC(sw2.C)

	a.Outlet.On.ValueRequestFunc = func(*http.Request) (any, int) {
		return nil, JSONStatusResourceBusy
	}

	srv, err := NewServer(NewMemStore(), a.A)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(
		http.MethodGet,
		fmt.Sprintf("/characteristics?id=%d.%d,%[1]d.%[3]d", a.ID, sw1.ID, sw2.ID),
		nil,
	)
	w := httptest.NewRecorder()

	srv.setSession(req.RemoteAddr, &session{})
	srv.ss.Handler.ServeHTTP(w, req)
	if is, want := w.Code, http.StatusMultiStatus; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	body := fmt.Sprintf(
		"{\"characteristics\":[{\"aid\":%d,\"iid\":%d,\"status\":%d},{\"aid\":%[1]d,\"iid\":%[4]d,\"value\":false,\"status\":0}]}",
		a.ID,
		sw1.ID,
		JSONStatusResourceBusy,
		sw2.ID,
	)
	if is, want := w.Body.String(), body; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestStringNormalization(t *testing.T) {
	t.Parallel()

	tests := []struct {
		is   string
		want string
	}{
		{"daß", "dass"},
		{"Pâté", "Pate"},
	}

	for _, test := range tests {
		if is, want := normalize(test.is), test.want; is != want {
			t.Fatalf("%v != %v", is, want)
		}
	}
}
