package main

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed assets/events.json
var telemetryEventsBytes []byte

const appVersion = "1.3.0"

// analyticsEndpoint is optionally embedded at build time via:
// -ldflags "-X main.analyticsEndpoint=https://..."
var analyticsEndpoint string

type TelemetryService struct {
	mu        sync.Mutex
	configDir string
	endpoint  string
	spec      map[string][]string
	started   bool
	enabled   bool
	identity  string
	sessionID uint64
	last      map[string]time.Time
}

func validateAnalyticsEndpoint(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	if u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && u.Path == "/v1/events" {
		return raw
	}
	return ""
}

func NewTelemetryService(configDir string) *TelemetryService {
	return newTelemetryServiceWithEndpoint(configDir, analyticsEndpoint)
}

func newTelemetryServiceWithEndpoint(configDir, rawEndpoint string) *TelemetryService {
	spec := map[string][]string{}
	_ = json.Unmarshal(telemetryEventsBytes, &spec)
	return &TelemetryService{
		configDir: configDir,
		endpoint:  validateAnalyticsEndpoint(rawEndpoint),
		spec:      spec,
		last:      make(map[string]time.Time),
	}
}

func (t *TelemetryService) Configured() bool {
	return t.endpoint != ""
}

func (t *TelemetryService) Valid(event string, value *string) bool {
	choices, ok := t.spec[event]
	if !ok {
		return false
	}
	if len(choices) == 0 {
		return value == nil || *value == ""
	}
	if value == nil {
		return false
	}
	for _, c := range choices {
		if c == *value {
			return true
		}
	}
	return false
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func isUUIDLike(s string) bool {
	s = strings.TrimSpace(s)
	return len(s) == 36 && s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-'
}

func (t *TelemetryService) Configure(enabled bool) error {
	t.mu.Lock()
	configured := t.endpoint != ""
	idPath := filepath.Join(t.configDir, "usage-id")

	if enabled && configured {
		if t.identity == "" {
			raw, _ := os.ReadFile(idPath)
			id := strings.TrimSpace(string(raw))
			if !isUUIDLike(id) {
				id = newUUIDv4()
			}
			if err := os.MkdirAll(t.configDir, 0o755); err != nil {
				t.mu.Unlock()
				return err
			}
			if err := os.WriteFile(idPath, []byte(id), 0o644); err != nil {
				t.mu.Unlock()
				return fmt.Errorf("Could not save usage preference: %w", err)
			}
			t.identity = id
		}
	} else {
		t.identity = ""
		clear(t.last)
		if err := os.Remove(idPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.mu.Unlock()
			return fmt.Errorf("Could not reset usage identifier: %w", err)
		}
	}

	t.enabled = enabled && configured
	var initial map[string]any
	if !t.started {
		t.started = true
		t.sessionID = nowMS() / 1000
		if t.enabled && t.identity != "" {
			initial = t.usagePayload("desktop_open", nil)
		} else {
			initial = map[string]any{
				"schema":  1,
				"mode":    "basic",
				"event":   "desktop_open",
				"version": appVersion,
			}
		}
	}
	t.mu.Unlock()

	if initial != nil {
		t.sendAsync(initial)
	}
	return nil
}

func (t *TelemetryService) usagePayload(event string, value *string) map[string]any {
	plat := runtime.GOOS
	if plat == "darwin" {
		plat = "macos"
	}
	p := map[string]any{
		"schema":     1,
		"mode":       "usage",
		"event":      event,
		"version":    appVersion,
		"client_id":  t.identity,
		"session_id": t.sessionID,
		"platform":   plat,
	}
	if value != nil && *value != "" {
		p["value"] = *value
	}
	return p
}

func (t *TelemetryService) Track(event string, value *string) {
	if !t.Valid(event, value) || event == "desktop_open" {
		return
	}
	t.mu.Lock()
	if !t.enabled || t.identity == "" {
		t.mu.Unlock()
		return
	}
	valStr := ""
	if value != nil {
		valStr = *value
	}
	key := event + ":" + valStr
	if prev, ok := t.last[key]; ok && time.Since(prev) < 30*time.Second {
		t.mu.Unlock()
		return
	}
	t.last[key] = time.Now()
	payload := t.usagePayload(event, value)
	t.mu.Unlock()

	t.sendAsync(payload)
}

func (t *TelemetryService) sendAsync(payload map[string]any) {
	if t.endpoint == "" {
		return
	}
	go func() {
		if payload["mode"] == "usage" {
			t.mu.Lock()
			ok := t.enabled && t.identity == payload["client_id"]
			t.mu.Unlock()
			if !ok {
				return
			}
		}
		body, err := json.Marshal(payload)
		if err != nil {
			return
		}
		req, err := http.NewRequest(http.MethodPost, t.endpoint, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "NeoHtop/"+appVersion)
		client := &http.Client{
			Timeout: 4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		resp, err := client.Do(req)
		if err == nil && resp != nil {
			_ = resp.Body.Close()
		}
	}()
}
