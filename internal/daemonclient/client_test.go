package daemonclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/b1ug/nb1/internal/control"
	"github.com/b1ug/nb1/internal/playback"
)

const testClientToken = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"

func TestEndpointBoundary(t *testing.T) {
	if DefaultEndpoint != "http://127.0.0.1:5885" {
		t.Fatal("unexpected default daemon endpoint:", DefaultEndpoint)
	}
	for _, endpoint := range []string{"http://127.0.0.1:8931", "http://localhost:8931/", "http://[::1]:8931"} {
		client, err := New(endpoint)
		if err != nil {
			t.Errorf("%s: %v", endpoint, err)
		} else {
			client.Close()
		}
	}
	for _, endpoint := range []string{"https://127.0.0.1:8931", "http://example.com", "http://192.168.1.1", "http://user:pass@localhost", "http://localhost/v1", "http://localhost?token=x", "http://localhost#x", ":bad"} {
		if client, err := New(endpoint); err == nil {
			client.Close()
			t.Errorf("accepted %s", endpoint)
		}
	}
}

func TestLoopbackAPIClientSendsOnlyItsConfiguredCredential(t *testing.T) {
	for _, mode := range []struct {
		name  string
		token string
		want  string
	}{
		{"default", "", ""},
		{"authenticated", testClientToken, "Bearer " + testClientToken},
	} {
		t.Run(mode.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				values := r.Header.Values("Authorization")
				if mode.token == "" && len(values) != 0 || mode.token != "" && (len(values) != 1 || values[0] != mode.want) {
					t.Error("unexpected Authorization header")
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/healthz":
					fmt.Fprint(w, `{"status":"ok","api_version":"v1"}`)
				case "/v1/patterns":
					fmt.Fprint(w, `[]`)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			client, err := NewWithToken(server.URL, mode.token)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if _, err := client.Health(context.Background()); err != nil {
				t.Fatal(err)
			}
			if _, err := client.SequencePatterns(context.Background()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDaemonSnapshotsRequireCompleteHTTPResponses(t *testing.T) {
	for _, path := range []string{"/healthz", "/v1/devices"} {
		for _, tc := range []struct {
			name   string
			status int
			suffix string
			cut    bool
			valid  bool
		}{
			{"complete with extension", 200, " \n", false, true},
			{"partial HTTP status", 206, "", false, false},
			{"incomplete body", 200, "", true, false},
			{"second JSON value", 200, "\n{}", false, false},
			{"oversized padding", 200, strings.Repeat(" ", 2<<20), false, false},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				payload := `{"status":"ok","api_version":"v1","extension":true}`
				if path == "/v1/devices" {
					payload = `[{"serial":"20000001","connection":"online","extension":true}]`
				}
				payload += tc.suffix
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != http.MethodGet || r.URL.Path != path {
						t.Errorf("unexpected request %s %s", r.Method, r.URL)
					}
					w.Header().Set("Content-Type", "application/json")
					if tc.cut {
						w.Header().Set("Content-Length", fmt.Sprint(len(payload)+10))
					}
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, payload)
				}))
				defer server.Close()
				client, err := New(server.URL)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				var got bool
				if path == "/healthz" {
					health, e := client.Health(t.Context())
					err = e
					got = health.Status == "ok"
				} else {
					devices, e := client.Devices(t.Context())
					err = e
					got = len(devices) == 1 && devices[0].Serial == "20000001"
				}
				if tc.valid {
					if err != nil || !got {
						t.Fatalf("valid snapshot lost: got=%t err=%v", got, err)
					}
					return
				}
				var decode *DecodeError
				if got || !errors.As(err, &decode) || decode.Status != tc.status {
					t.Fatalf("expected no snapshot and a response error, got=%t err=%v", got, err)
				}
			})
		}
	}
}

func TestAuthenticatedDialRejectsNonLoopbackResolution(t *testing.T) {
	for _, address := range []string{"127.0.0.1:8931", "[::1]:8931"} {
		if err := loopbackOnly(context.Background(), "tcp", address, nil); err != nil {
			t.Errorf("loopback address rejected: %v", err)
		}
	}
	for _, address := range []string{"192.0.2.1:8931", "localhost:8931", "[2001:db8::1]:8931"} {
		if err := loopbackOnly(context.Background(), "tcp", address, nil); err == nil {
			t.Errorf("unverified socket address accepted: %s", address)
		}
	}
}

func TestPlaybackRequestsRejectInvalidLimitsLocally(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid limit reached the daemon: %s", r.URL)
	}))
	defer server.Close()
	client, err := New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, limit := range []int{-1, playback.MaxHistoryLimit + 1} {
		if result, err := client.PlaybackRequests(t.Context(), limit); err == nil || result.Requests != nil {
			t.Fatalf("limit %d: result=%v err=%v", limit, result, err)
		}
	}
}

func TestPlaybackRequestsAtMaxHistoryLimit(t *testing.T) {
	serial := strings.Repeat("x", 128)
	requestID := "req_9223372036854775807_" + strings.Repeat("a", 32)
	jobID := strings.Repeat("j", 64)
	rows := make([]control.PlaybackRequest, playback.MaxHistoryLimit)
	for i := range rows {
		rows[i] = control.PlaybackRequest{
			ID: uint64(len(rows) - i), ReceivedAt: time.Date(2026, 11, 26, 12, 0, 0, 123456789, time.UTC),
			Kind: "sequence", Decision: "suppressed", Reason: "runtime_override_suppress",
			Target: serial, RequestID: requestID, JobID: jobID,
		}
	}
	body, err := json.Marshal(PlaybackRequests{Requests: rows, Limit: len(rows), Count: len(rows)})
	if err != nil || len(body) <= 4<<20 {
		t.Fatalf("expected a full history over 4 MiB, got %d bytes: %v", len(body), err)
	}
	for _, tc := range []struct {
		name    string
		padding int
	}{
		{"all decisions", 0},
		{"over the history byte limit", maxPlaybackHistoryResponseBytes + 1 - len(body)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.Write(body)
				w.Write(bytes.Repeat([]byte(" "), tc.padding))
			}))
			defer server.Close()
			client, err := New(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			got, err := client.PlaybackRequests(t.Context(), len(rows))
			if tc.padding > 0 {
				var malformed *DecodeError
				if !errors.As(err, &malformed) || got.Requests != nil {
					t.Fatalf("oversized response: count=%d error=%v", got.Count, err)
				}
				return
			}
			if err != nil || got.Count != len(rows) || !slices.Equal(got.Requests, rows) {
				t.Fatalf("full history: count=%d error=%v", got.Count, err)
			}
		})
	}
}
