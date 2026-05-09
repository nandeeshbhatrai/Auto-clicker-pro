package hotkey

import (
	"fmt"
	"strings"
)

type Definition struct {
	ID   int
	Name string
	Spec string
}

type Parsed struct {
	Modifiers uint32
	VK        uint32
}

func Parse(spec string) (Parsed, error) {
	parts := strings.Split(spec, "+")
	var parsed Parsed
	for _, raw := range parts {
		part := strings.TrimSpace(strings.ToUpper(raw))
		if part == "" {
			continue
		}
		switch part {
		case "CTRL", "CONTROL":
			parsed.Modifiers |= modControl
		case "ALT":
			parsed.Modifiers |= modAlt
		case "SHIFT":
			parsed.Modifiers |= modShift
		case "WIN", "WINDOWS":
			parsed.Modifiers |= modWin
		default:
			vk, ok := virtualKey(part)
			if !ok {
				return Parsed{}, fmt.Errorf("unsupported hotkey key %q", part)
			}
			parsed.VK = vk
		}
	}
	if parsed.VK == 0 {
		return Parsed{}, fmt.Errorf("hotkey %q does not contain a key", spec)
	}
	return parsed, nil
}

func virtualKey(value string) (uint32, bool) {
	if len(value) == 1 {
		switch {
		case value[0] >= 'A' && value[0] <= 'Z':
			return uint32(value[0]), true
		case value[0] >= '0' && value[0] <= '9':
			return uint32(value[0]), true
		}
	}
	switch value {
	case "F1":
		return 0x70, true
	case "F2":
		return 0x71, true
	case "F3":
		return 0x72, true
	case "F4":
		return 0x73, true
	case "F5":
		return 0x74, true
	case "F6":
		return 0x75, true
	case "F7":
		return 0x76, true
	case "F8":
		return 0x77, true
	case "F9":
		return 0x78, true
	case "F10":
		return 0x79, true
	case "F11":
		return 0x7A, true
	case "F12":
		return 0x7B, true
	case "SPACE":
		return 0x20, true
	case "TAB":
		return 0x09, true
	case "ENTER", "RETURN":
		return 0x0D, true
	case "ESC", "ESCAPE":
		return 0x1B, true
	case "BACKSPACE":
		return 0x08, true
	case "INSERT":
		return 0x2D, true
	case "DELETE":
		return 0x2E, true
	case "HOME":
		return 0x24, true
	case "END":
		return 0x23, true
	case "PAGEUP", "PGUP":
		return 0x21, true
	case "PAGEDOWN", "PGDN":
		return 0x22, true
	}
	return 0, false
}
