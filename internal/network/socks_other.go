//go:build !windows

package network

func platformReplyCode(error) (byte, bool) {
	return 0, false
}
