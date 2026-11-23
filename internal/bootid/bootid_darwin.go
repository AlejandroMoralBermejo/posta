package bootid

import (
	"time"

	"golang.org/x/sys/unix"
)

func current() (string, error) {
	tv, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return "", err
	}
	return fromBootTime("darwin-", time.Unix(tv.Sec, int64(tv.Usec)*1000)), nil
}
