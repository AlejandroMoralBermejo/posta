package bootid

import (
	"time"

	"golang.org/x/sys/windows"
)

var getTickCount64 = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount64")

func current() (string, error) {
	if err := getTickCount64.Find(); err != nil {
		return "", err
	}
	ms, _, _ := getTickCount64.Call()
	return fromBootTime("windows-", time.Now().Add(-time.Duration(ms)*time.Millisecond)), nil
}
