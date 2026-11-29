package httpapi

import (
	"net/http"
	"time"
)

type rootWelcome struct {
	Service       string    `json:"service"`
	Tagline       string    `json:"tagline"`
	Version       string    `json:"version"`
	Status        string    `json:"status"`
	StartedAt     time.Time `json:"started_at"`
	UptimeSeconds int64     `json:"uptime_seconds"`
	APIProfile    string    `json:"api_profile"`
	APIVersion    string    `json:"api_version"`
	ConsoleName   string    `json:"console_name,omitempty"`
	ConsoleURL    string    `json:"console_url,omitempty"`
	HealthURL     string    `json:"health_url"`
}

// WithServiceVersion sets the executable version shown by the local welcome response.
func WithServiceVersion(version string) Option {
	return func(h *handler) { h.serviceVersion = version }
}

func (h *handler) serveWelcome(w http.ResponseWriter, r *http.Request) {
	if !method(w, r, http.MethodGet) || !frameNoBodyOrQuery(w, r) {
		return
	}

	response := rootWelcome{
		Service:       "nb1",
		Tagline:       "A little light goes a long way.",
		Version:       h.serviceVersion,
		Status:        "running",
		StartedAt:     h.startedAt.UTC().Truncate(time.Second),
		UptimeSeconds: int64(time.Since(h.startedAt) / time.Second),
		APIProfile:    "sequence-v1",
		APIVersion:    "v1",
		HealthURL:     "/healthz",
	}
	if h.localAPI == nil {
		response.ConsoleName = "nb1 Workbench"
		response.ConsoleURL = "/demo/"
	}
	writeJSON(w, http.StatusOK, response)
}
