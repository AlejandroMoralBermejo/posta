//go:build !linux && !darwin && !windows

package bootid

import "errors"

func current() (string, error) { return "", errors.New("bootid: sistema operativo no soportado") }
