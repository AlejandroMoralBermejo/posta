package bootid

import (
	"os"
	"strings"
)

func current() (string, error) {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", err
	}
	return "linux-" + strings.TrimSpace(string(b)), nil
}
