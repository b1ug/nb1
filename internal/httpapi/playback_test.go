package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/b1ug/nb1/internal/control"
	"github.com/b1ug/nb1/internal/httpapi"
	"github.com/b1ug/nb1/internal/playback"
)

func TestPlaybackSuppressionPrecedesOfflineErrorsForResolvedDevices(t *testing.T) {
	const serial = "20000001"
	for _, tc := range []struct{ name, defaultSerial string }{
		{"configured default", serial}, {"sole managed device", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, _ := routedSequenceServer(t, []string{serial}, routedSequenceDriver{}, tc.defaultSerial, false)
			const jobs = "/v1/jobs"
			const auto = `{"id":"automatic","action":{"kind":"off"}}`
			const explicit = `{"id":"explicit","serial":"20000001","action":{"kind":"off"}}`
			sequenceLibraryResponse(t, server, "POST", "/v1/playback/override", `{"mode":"suppress","duration_ms":60000}`, 200)
			for _, body := range []string{auto, explicit} {
				got := sequenceLibraryResponse(t, server, "POST", jobs, body, 423)
				if !strings.Contains(string(got), `"code":"playback_suppressed"`) {
					t.Fatalf("unexpected rejection: %s", got)
				}
			}
			var history struct{ Requests []control.PlaybackRequest }
			data := sequenceLibraryResponse(t, server, "GET", "/v1/playback/requests", "", 200)
			if err := json.Unmarshal(data, &history); err != nil || len(history.Requests) != 2 {
				t.Fatalf("history=%s err=%v", data, err)
			}
			for i, id := range []string{"explicit", "automatic"} {
				row := history.Requests[i]
				if row.JobID != id || row.Target != serial || row.Decision != "suppressed" {
					t.Fatalf("unexpected decision: %+v", row)
				}
				sequenceLibraryResponse(t, server, "GET", jobs+"/"+id, "", 404)
			}
			sequenceLibraryResponse(t, server, "DELETE", "/v1/playback/override", "", 200)
			sequenceLibraryResponse(t, server, "POST", jobs, auto, 503)
		})
	}
}

func TestPlaybackHTTPPolicyOverrideAndSuppressedAdmission(t *testing.T) {
	backend := &sequenceRouteBackend{}
	engine, err := control.New(routedSequenceDriver{"20000001": backend}, control.Options{
		Serials: []string{"20000001"}, PlaybackPolicy: playback.Policy{Mode: playback.ModeNever, HistoryLimit: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	legacy := httptest.NewRecorder()
	httpapi.New(engine).ServeHTTP(legacy, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/v1/playback", nil))
	if legacy.Code != http.StatusNotFound {
		t.Fatalf("Playback routes escaped the sequence-v1 profile: HTTP %d", legacy.Code)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := engine.Close(ctx); err != nil {
			t.Error(err)
		}
	})
	deadline := time.Now().Add(time.Second)
	for {
		state, _ := engine.Device("20000001")
		if state.Connection == "online" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("device did not connect: %+v", state)
		}
		time.Sleep(time.Millisecond)
	}
	server := httptest.NewServer(httpapi.New(engine, httpapi.WithSequenceAPI()))
	t.Cleanup(server.Close)
	request := func(t *testing.T, method, path, body string, wantStatus int, out any) {
		t.Helper()
		var payload *strings.Reader
		if body == "" {
			payload = strings.NewReader("")
		} else {
			payload = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, server.URL+path, payload)
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != wantStatus {
			t.Fatalf("%s %s: HTTP %d, want %d", method, path, response.StatusCode, wantStatus)
		}
		if out != nil {
			if err := json.NewDecoder(response.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var status control.PlaybackState
	request(t, http.MethodGet, "/v1/playback", "", http.StatusOK, &status)
	if status.Mode != "never" || status.Status != "suppressed" {
		t.Fatalf("initial status=%+v", status)
	}
	t.Run("invalid override leaves policy unchanged", func(t *testing.T) {
		const permit = `{"mode":"permit","duration_ms":60000}`
		for _, tc := range []struct{ query, body string }{
			{"?serial=20000001", permit},
			{"?dry_run=true", permit},
			{"?", permit},
			{"", `{"mode":"permit","duration_ms":60000,"unexpected":true}`},
		} {
			var rejection httpapi.ErrorResponse
			request(t, http.MethodPost, "/v1/playback/override"+tc.query, tc.body, http.StatusBadRequest, &rejection)
			var current control.PlaybackState
			request(t, http.MethodGet, "/v1/playback", "", http.StatusOK, &current)
			if rejection.Error.Code != "invalid_request" || current.Status != "suppressed" || current.Override != nil {
				t.Fatalf("query %q: rejection=%+v state=%+v", tc.query, rejection, current)
			}
		}
	})
	t.Run("history accepts only a single limit", func(t *testing.T) {
		for _, query := range []string{"?limti=2", "?limit=2&extra=1", "?limit=2&limit=2", "?", "?&", "?limit=1&", "?limit=0", "?limit=10001", "?limit=-1"} {
			var rejection httpapi.ErrorResponse
			request(t, http.MethodGet, "/v1/playback/requests"+query, "", http.StatusBadRequest, &rejection)
			if rejection.Error.Code != "invalid_request" {
				t.Fatalf("query %q: rejection=%+v", query, rejection)
			}
		}
	})
	var history struct {
		Requests []control.PlaybackRequest `json:"requests"`
		Limit    int                       `json:"limit"`
		Count    int                       `json:"count"`
	}
	request(t, http.MethodGet, "/v1/playback/requests", "", http.StatusOK, &history)
	if history.Requests == nil || len(history.Requests) != 0 || history.Count != 0 {
		t.Fatalf("empty history must be an empty array: %+v", history)
	}
	request(t, http.MethodPost, "/v1/jobs", `{"id":"blocked-job","serial":"20000001","action":{"kind":"off"}}`, http.StatusLocked, nil)
	request(t, http.MethodGet, "/v1/jobs/blocked-job", "", http.StatusNotFound, nil)
	if len(backend.steps) != 0 {
		t.Fatalf("suppressed request reached hardware: %+v", backend.steps)
	}
	request(t, http.MethodGet, "/v1/playback/requests", "", http.StatusOK, &history)
	if len(history.Requests) != 1 || history.Count != 1 || history.Limit != 10 || history.Requests[0].Decision != "suppressed" || history.Requests[0].JobID != "blocked-job" {
		t.Fatalf("history=%+v", history)
	}
	request(t, http.MethodPost, "/v1/playback/override", `{"mode":"suppress","duration_ms":60000}`, http.StatusOK, &status)
	if status.Status != "suppressed" || status.Override == nil || status.Override.Mode != "suppress" {
		t.Fatalf("suppress status=%+v", status)
	}
	request(t, http.MethodPost, "/v1/jobs", `{"id":"blocked-by-override","serial":"20000001","action":{"kind":"off"}}`, http.StatusLocked, nil)
	request(t, http.MethodGet, "/v1/playback/requests?limit=1", "", http.StatusOK, &history)
	if history.Limit != 1 || history.Count != 1 || len(history.Requests) != 1 || history.Requests[0].JobID != "blocked-by-override" {
		t.Fatalf("latest request=%+v", history)
	}
	request(t, http.MethodPost, "/v1/playback/override", `{"mode":"permit","duration_ms":60000}`, http.StatusOK, &status)
	if status.Status != "allowed" || status.Override == nil {
		t.Fatalf("permit status=%+v", status)
	}
	status = control.PlaybackState{}
	request(t, http.MethodDelete, "/v1/playback/override", "", http.StatusOK, &status)
	if status.Status != "suppressed" || status.Override != nil {
		t.Fatalf("clear status=%+v", status)
	}
}
