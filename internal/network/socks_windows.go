//go:build windows

package network

import (
	"errors"

	"golang.org/x/sys/windows"
)

func platformReplyCode(err error) (byte, bool) {
	switch {
	case errors.Is(err, windows.WSAECONNREFUSED):
		return repConnRefused, true
	case errors.Is(err, windows.WSAENETUNREACH):
		return repNetUnreachable, true
	case errors.Is(err, windows.WSAEHOSTUNREACH):
		return repHostUnreachable, true
	default:
		return 0, false
	}
}
