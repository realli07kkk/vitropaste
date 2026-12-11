package platform

import (
	"fmt"
	"strings"
)

type Shortcut struct {
	Key                     string
	Alt, Ctrl, Shift, Super bool
}

func ParseShortcut(value string) (Shortcut, error) {
	var k Shortcut
	if strings.TrimSpace(value) == "" {
		return k, nil
	}
	for part := range strings.SplitSeq(value, "+") {
		s := strings.ToUpper(strings.TrimSpace(part))
		switch s {
		case "ALT", "OPTION":
			k.Alt = true
		case "CTRL", "CONTROL":
			k.Ctrl = true
		case "SHIFT":
			k.Shift = true
		case "WIN", "SUPER", "COMMAND", "CMD", "META":
			k.Super = true
		default:
			if k.Key != "" || s == "" {
				return Shortcut{}, fmt.Errorf("invalid shortcut %q", value)
			}
			k.Key = s
		}
	}
	if k.Key == "" {
		return Shortcut{}, fmt.Errorf("shortcut has no key: %q", value)
	}
	return k, nil
}
