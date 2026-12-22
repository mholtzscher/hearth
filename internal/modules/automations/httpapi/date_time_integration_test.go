//go:build integration

package httpapi_test

import (
	"net/http"
	"testing"
)

func TestDateTimeDefinitionRoundTrip(t *testing.T) {
	t.Parallel()
	const original = `{"name":"Evening","enabled":false,"triggers":[],
		"conditions":{"id":"evening","kind":"date_time","annual":{"start":"12-01","end":"01-06"},"time":{"start":"15:00","end":"21:00"}},
		"steps":[{"id":"wait","kind":"delay","duration_ms":10}]}`
	const replacement = `{"name":"Overnight","enabled":false,"triggers":[],
		"conditions":{"id":"season","kind":"date_time","date":{"start":"2026-12-01","end":"2027-01-06"},"months":[12,1]},
		"steps":[{"id":"check","kind":"if","conditions":{"id":"night","kind":"date_time","time":{"start":"22:00","end":"06:00"}},
			"then":[{"id":"pick","kind":"choose","branches":[{"id":"first","conditions":{"id":"days","kind":"date_time","weekdays":["sun","mon"]},
				"steps":[{"id":"wait","kind":"delay","duration_ms":10}]}]}]}]}`
	definition := exactJSONObject(t, original)
	router, _ := newAutomationHTTP(t, newAPIDevices())
	const collection = "/v1/automations"
	created := performJSON(router, http.MethodPost, collection, original)
	if created.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", created.Code, created.Body)
	}
	id := decodeAutomation(t, created).ID
	path := collection + "/" + id
	read := func() map[string]any { return pageObject(t, restJSON(t, router, path)) }
	if canonicalJSON(t, read()["definition"]) != canonicalJSON(t, definition) {
		t.Fatalf("created definition changed: %v", read())
	}
	baseline := canonicalJSON(t, read())
	for _, fields := range []string{
		``, `,"time":null`, `,"time":{"start":"10:00"}`, `,"time":{"start":"10:00","end":"11:00","zone":"UTC"}`,
		`,"time":{"start":"15:00","end":"15:00"}`, `,"time":{"start":"9:00","end":"15:00"}`,
		`,"time":{"start":"12:60","end":"15:00"}`, `,"date":{"start":"2026-01-02","end":"2026-01-01"}`,
		`,"date":{"start":"2025-02-29","end":"2025-03-01"}`, `,"annual":{"start":"04-31","end":"05-01"}`,
		`,"weekdays":["mon","mon"]`, `,"weekdays":["Mon"]`, `,"months":[]`, `,"months":[13]`,
		`,"months":[1,1]`, `,"months":["1"]`, `,"months":[1],"timezone":"UTC"`,
	} {
		definition["conditions"] = exactJSONObject(t, `{"id":"evening","kind":"date_time"`+fields+`}`)
		assertDefinitionWriteRejected(t, router, id, canonicalJSON(t, definition))
	}
	if got := canonicalJSON(t, read()); got != baseline {
		t.Fatalf("failed replacement changed revision: %s", got)
	}
	if ids := pageItemIDs(t, restJSON(t, router, collection)); len(ids) != 1 || ids[0] != id {
		t.Fatalf("failed create wrote records: %v", ids)
	}
	body := `{"expected_revision":1,"definition":` + replacement + `}`
	if response := performJSON(router, http.MethodPut, path, body); response.Code != http.StatusOK {
		t.Fatalf("replace = %d: %s", response.Code, response.Body)
	}
	saved := read()
	if canonicalJSON(t, saved["revision"]) != "2" ||
		canonicalJSON(t, saved["definition"]) != canonicalJSON(t, exactJSONObject(t, replacement)) {
		t.Fatalf("replacement changed: %v", saved)
	}
}
