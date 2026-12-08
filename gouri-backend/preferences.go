package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
)

//go:embed assets/default-config.json
var defaultConfigBytes []byte

type PreferencesSnapshot struct {
	Config   map[string]any `json:"config"`
	Revision uint64         `json:"revision"`
	Ready    bool           `json:"ready"`
}

type PreferencesService struct {
	mu        sync.Mutex
	configDir string
	snapshot  PreferencesSnapshot
	onChange  func(PreferencesSnapshot)
	telemetry *TelemetryService
}

func defaultPreferencesMap() map[string]any {
	var m map[string]any
	if err := json.Unmarshal(defaultConfigBytes, &m); err != nil {
		return map[string]any{
			"appearance": map[string]any{
				"columnVisibility": map[string]any{"name": true},
			},
			"behavior": map[string]any{
				"itemsPerPage":        float64(15),
				"refreshRate":         float64(3000),
				"menuBarEnabled":      true,
				"keepRunning":         false,
				"defaultStatusFilter": "all",
				"processView":         "flat",
				"usageAnalytics":      false,
			},
		}
	}
	return m
}

func cloneMap(in map[string]any) map[string]any {
	b, _ := json.Marshal(in)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

func NewPreferencesService(configDir string, telemetry *TelemetryService, onChange func(PreferencesSnapshot)) *PreferencesService {
	return &PreferencesService{
		configDir: configDir,
		snapshot: PreferencesSnapshot{
			Config:   defaultPreferencesMap(),
			Revision: 0,
			Ready:    false,
		},
		onChange:  onChange,
		telemetry: telemetry,
	}
}

func validItemsPerPage(n int64) bool {
	switch n {
	case 15, 25, 50, 100, 250, 500:
		return true
	}
	return false
}

func asUint64(v any) (uint64, bool) {
	switch n := v.(type) {
	case float64:
		if n >= 0 && n == float64(uint64(n)) {
			return uint64(n), true
		}
	case int:
		if n >= 0 {
			return uint64(n), true
		}
	case int64:
		if n >= 0 {
			return uint64(n), true
		}
	case uint64:
		return n, true
	case json.Number:
		if i, err := n.Int64(); err == nil && i >= 0 {
			return uint64(i), true
		}
	}
	return 0, false
}

func mergePreferences(config map[string]any, patch map[string]any) {
	if patch == nil {
		return
	}
	for _, group := range []string{"appearance", "behavior"} {
		values, ok := patch[group].(map[string]any)
		if !ok {
			continue
		}
		targetGroup, ok := config[group].(map[string]any)
		if !ok {
			continue
		}
		for key, value := range values {
			if group == "appearance" && key == "columnVisibility" {
				cols, ok := value.(map[string]any)
				if !ok {
					continue
				}
				targetCols, ok := targetGroup[key].(map[string]any)
				if !ok {
					continue
				}
				for col, vis := range cols {
					if _, exists := targetCols[col]; exists {
						if b, isBool := vis.(bool); isBool {
							targetCols[col] = b
						}
					}
				}
				continue
			}
			if group != "behavior" {
				continue
			}
			valid := false
			switch key {
			case "itemsPerPage":
				if n, ok := asUint64(value); ok && validItemsPerPage(int64(n)) {
					valid = true
					value = float64(n)
				}
			case "refreshRate":
				if n, ok := asUint64(value); ok && n >= 1000 && n <= 30000 {
					valid = true
					value = float64(n)
				}
			case "menuBarEnabled", "keepRunning", "usageAnalytics":
				_, valid = value.(bool)
			case "processView":
				if s, ok := value.(string); ok && (s == "flat" || s == "tree") {
					valid = true
				}
			case "defaultStatusFilter":
				if s, ok := value.(string); ok {
					switch s {
					case "all", "running", "sleeping", "idle", "unknown":
						valid = true
					}
				}
			}
			if valid {
				targetGroup[key] = value
			}
		}
	}
	if app, ok := config["appearance"].(map[string]any); ok {
		if cols, ok := app["columnVisibility"].(map[string]any); ok {
			cols["name"] = true
		}
	}
}

func persistPreferences(path string, config map[string]any) error {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("Could not create settings folder: %w", err)
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("Could not save settings: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("Could not replace settings: %w", err)
	}
	return nil
}

func loadPreferences(path string, legacy map[string]any) (map[string]any, error) {
	var existing map[string]any
	data, err := os.ReadFile(path)
	if err == nil {
		if err := json.Unmarshal(data, &existing); err != nil {
			return nil, fmt.Errorf("Could not read settings: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("Could not read settings: %w", err)
	}

	source := existing
	if source == nil {
		source = legacy
	}
	if source == nil {
		return nil, nil
	}
	cfg := defaultPreferencesMap()
	mergePreferences(cfg, source)
	if existing == nil {
		if err := persistPreferences(path, cfg); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

func usageAnalyticsEnabled(cfg map[string]any) bool {
	if beh, ok := cfg["behavior"].(map[string]any); ok {
		if b, ok := beh["usageAnalytics"].(bool); ok {
			return b
		}
	}
	return false
}

func (p *PreferencesService) settingsPath() string {
	return filepath.Join(p.configDir, "settings.json")
}

func (p *PreferencesService) Read(windowLabel string, legacy map[string]any) (PreferencesSnapshot, error) {
	migrate := windowLabel == "main"
	p.mu.Lock()
	var notify *PreferencesSnapshot
	if !p.snapshot.Ready {
		var legacyArg map[string]any
		if migrate {
			legacyArg = legacy
		}
		loaded, err := loadPreferences(p.settingsPath(), legacyArg)
		if err != nil {
			p.mu.Unlock()
			return PreferencesSnapshot{}, err
		}
		if loaded != nil {
			p.snapshot.Config = loaded
			p.snapshot.Ready = true
			p.snapshot.Revision++
			snap := PreferencesSnapshot{
				Config:   cloneMap(p.snapshot.Config),
				Revision: p.snapshot.Revision,
				Ready:    p.snapshot.Ready,
			}
			notify = &snap
		}
	}
	if migrate && p.snapshot.Ready && p.telemetry != nil {
		if err := p.telemetry.Configure(usageAnalyticsEnabled(p.snapshot.Config)); err != nil {
			p.mu.Unlock()
			return PreferencesSnapshot{}, err
		}
	}
	out := PreferencesSnapshot{
		Config:   cloneMap(p.snapshot.Config),
		Revision: p.snapshot.Revision,
		Ready:    p.snapshot.Ready,
	}
	cb := p.onChange
	p.mu.Unlock()

	if notify != nil && cb != nil {
		cb(*notify)
	}
	return out, nil
}

func (p *PreferencesService) Update(patch map[string]any) (PreferencesSnapshot, error) {
	p.mu.Lock()
	if !p.snapshot.Ready {
		p.mu.Unlock()
		return PreferencesSnapshot{}, errors.New("Settings are still starting. Try again shortly.")
	}
	next := cloneMap(p.snapshot.Config)
	mergePreferences(next, patch)
	var notify *PreferencesSnapshot
	if !reflect.DeepEqual(next, p.snapshot.Config) {
		path := p.settingsPath()
		if err := persistPreferences(path, next); err != nil {
			p.mu.Unlock()
			return PreferencesSnapshot{}, err
		}
		if p.telemetry != nil {
			if err := p.telemetry.Configure(usageAnalyticsEnabled(next)); err != nil {
				if rbErr := persistPreferences(path, p.snapshot.Config); rbErr != nil {
					p.mu.Unlock()
					return PreferencesSnapshot{}, fmt.Errorf("%v. %v", err, rbErr)
				}
				p.mu.Unlock()
				return PreferencesSnapshot{}, err
			}
		}
		p.snapshot.Config = next
		p.snapshot.Revision++
		snap := PreferencesSnapshot{
			Config:   cloneMap(p.snapshot.Config),
			Revision: p.snapshot.Revision,
			Ready:    p.snapshot.Ready,
		}
		notify = &snap
	}
	out := PreferencesSnapshot{
		Config:   cloneMap(p.snapshot.Config),
		Revision: p.snapshot.Revision,
		Ready:    p.snapshot.Ready,
	}
	cb := p.onChange
	p.mu.Unlock()

	if notify != nil && cb != nil {
		cb(*notify)
	}
	return out, nil
}
