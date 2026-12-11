//go:build e2e

package devices_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

type historyJourneyReport struct {
	ID          string  `json:"observation_id"`
	Observed    string  `json:"observed_at"`
	Received    string  `json:"adapter_received_at"`
	Source      *string `json:"source_updated_at"`
	Disposition string  `json:"disposition"`
	Rejection   *string `json:"rejection_code"`
	Value       any     `json:"value"`
}

func historyJourneyAwait(
	ctx context.Context,
	t *testing.T,
	client *http.Client,
	address, entity, id string,
) historyJourneyReport {
	t.Helper()
	var found historyJourneyReport
	coreharness.Eventually(t, 20*time.Second, func() (bool, error) {
		req, err := http.NewRequestWithContext(
			ctx,
			http.MethodGet,
			"http://"+address+"/v1/entities/"+entity+"/state/history?disposition=all",
			nil,
		)
		if err != nil {
			return false, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return false, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(resp.Body)
			return false, fmt.Errorf("audit GET status %d: %s", resp.StatusCode, body)
		}
		var page struct {
			Items []historyJourneyReport `json:"items"`
		}
		if err = json.NewDecoder(resp.Body).Decode(&page); err != nil {
			return false, err
		}
		for _, report := range page.Items {
			if report.ID == id {
				found = report
				return true, nil
			}
		}
		return false, nil
	})
	if found.Observed == "" || found.Received == "" {
		t.Fatalf("audit report lacks timestamps: %#v", found)
	}
	return found
}

func historyJourneyQuery(
	ctx context.Context,
	t *testing.T,
	client *http.Client,
	address, entity string,
	body, want map[string]any,
) {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"http://"+address+"/v1/entities/"+entity+"/state/history",
		bytes.NewReader(encoded),
	)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("history query POST status = %d, body = %s", resp.StatusCode, raw)
	}
	var actual any
	if err = json.Unmarshal(raw, &actual); err != nil {
		t.Fatal(err)
	}
	expectedJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var expected any
	if err = json.Unmarshal(expectedJSON, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("history query response\ngot: %s\nwant: %s", raw, expectedJSON)
	}
}

func historyJourneyProblem(
	ctx context.Context,
	t *testing.T,
	client *http.Client,
	address, entity string,
	body map[string]any,
	status int,
	code, field string,
) {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"http://"+address+"/v1/entities/"+entity+"/state/history", bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var problem struct {
		Code   string `json:"code"`
		Errors []struct {
			Location string `json:"location"`
		} `json:"errors"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&problem); err != nil {
		t.Fatal(err)
	}
	location := ""
	if len(problem.Errors) > 0 {
		location = problem.Errors[0].Location
	}
	if resp.StatusCode != status || problem.Code != code || location != field {
		t.Fatalf("%s: status %d code %q location %q, want %d %q %q", body, resp.StatusCode, problem.Code, location,
			status, code, field)
	}
}
