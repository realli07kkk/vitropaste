//go:build unix

package paths

import (
	"os"
	"path/filepath"
)

func Desktop() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Desktop"), nil
}
