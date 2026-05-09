package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"autoclicker/internal/hotkey"
)

const Version = 1

type ActionType string

const (
	ActionMouse ActionType = "mouse"
	ActionKey   ActionType = "key"
)

type Action struct {
	Type        ActionType `json:"type"`
	X           int        `json:"x,omitempty"`
	Y           int        `json:"y,omitempty"`
	Button      string     `json:"button,omitempty"`
	Key         string     `json:"key,omitempty"`
	DoubleClick  bool       `json:"double_click,omitempty"`
	DelayMS     int        `json:"delay_ms,omitempty"`
}

type Settings struct {
	Version         int      `json:"version"`
	SequenceLoop    bool     `json:"sequence_loop"`
	LoopDelayMS     int      `json:"loop_delay_ms"`
	Actions         []Action `json:"actions"`
	ToggleHotkey    string   `json:"toggle_hotkey"`
	ReloadHotkey    string   `json:"reload_hotkey"`
	QuitHotkey      string   `json:"quit_hotkey"`
	ClickIntervalMS int      `json:"click_interval_ms"`
	JitterMS        int      `json:"jitter_ms"`
	Button          string   `json:"button"`
	DoubleClick     bool     `json:"double_click"`
	MaxClicks       int      `json:"max_clicks"`
}

func Default() Settings {
	return Settings{
		Version:         Version,
		SequenceLoop:    true,
		LoopDelayMS:     0,
		Actions:         []Action{},
		ClickIntervalMS: 50,
		JitterMS:        0,
		Button:          "left",
		DoubleClick:     false,
		ToggleHotkey:    "F6",
		ReloadHotkey:    "F8",
		QuitHotkey:      "F9",
		MaxClicks:       0,
	}
}

func Load(path string) (Settings, error) {
	settings := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return settings, nil
		}
		return Settings{}, err
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return Settings{}, err
	}
	if settings.Version == 0 {
		settings.Version = Version
	}
	for i := range settings.Actions {
		settings.Actions[i] = settings.Actions[i].Normalize()
		if err := settings.Actions[i].Validate(); err != nil {
			return Settings{}, fmt.Errorf("action %d: %w", i+1, err)
		}
	}
	return settings, settings.Validate()
}

func Save(path string, settings Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(payload, '\n'), 0o644)
}

func ResolvePath() (string, error) {
	if value := strings.TrimSpace(os.Getenv("AUTOCLICKER_CONFIG")); value != "" {
		return value, nil
	}
	if value := strings.TrimSpace(os.Getenv("APPDATA")); value != "" {
		return filepath.Join(value, "AutoClicker", "config.json"), nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "AutoClicker", "config.json"), nil
}

func (s Settings) Validate() error {
	if s.Version == 0 {
		s.Version = Version
	}
	if s.LoopDelayMS < 0 {
		return fmt.Errorf("loop_delay_ms cannot be negative")
	}
	if s.ClickIntervalMS < 1 {
		s.ClickIntervalMS = 50
	}
	if s.JitterMS < 0 {
		return fmt.Errorf("jitter_ms cannot be negative")
	}
	if s.Button == "" {
		s.Button = "left"
	}
	switch strings.ToLower(strings.TrimSpace(s.Button)) {
	case "left", "right", "middle":
		s.Button = strings.ToLower(strings.TrimSpace(s.Button))
	default:
		return fmt.Errorf("unsupported button %q", s.Button)
	}
	if s.ToggleHotkey == "" {
		s.ToggleHotkey = "F6"
	}
	if s.ReloadHotkey == "" {
		s.ReloadHotkey = "F8"
	}
	if s.QuitHotkey == "" {
		s.QuitHotkey = "F9"
	}
	if s.MaxClicks < 0 {
		return fmt.Errorf("max_clicks cannot be negative")
	}
	return nil
}

func (a Action) Normalize() Action {
	a.Type = ActionType(strings.ToLower(strings.TrimSpace(string(a.Type))))
	a.Button = strings.ToLower(strings.TrimSpace(a.Button))
	a.Key = strings.TrimSpace(a.Key)
	return a
}

func (a Action) Validate() error {
	switch a.Type {
	case ActionMouse:
		if a.X < 0 || a.Y < 0 {
			return fmt.Errorf("mouse action coordinates must be non-negative")
		}
		switch a.Button {
		case "", "left", "right", "middle":
		default:
			return fmt.Errorf("unsupported mouse button %q", a.Button)
		}
		if a.DelayMS < 0 {
			return fmt.Errorf("delay_ms cannot be negative")
		}
	case ActionKey:
		if a.Key == "" {
			return fmt.Errorf("key action requires a key specification")
		}
		if _, err := hotkey.Parse(a.Key); err != nil {
			return err
		}
		if a.DelayMS < 0 {
			return fmt.Errorf("delay_ms cannot be negative")
		}
	default:
		return fmt.Errorf("unsupported action type %q", a.Type)
	}
	return nil
}
