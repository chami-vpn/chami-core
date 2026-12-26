//go:build windows

package freedom

import (
	go_errors "errors"
	"syscall"
)

const (
	wsaEMsgSize   syscall.Errno = 10040
	wsaEConnReset syscall.Errno = 10054
)

func isTransientUDPReadError(err error) bool {
	var errno syscall.Errno
	if go_errors.As(err, &errno) {
		return errno == wsaEMsgSize || errno == wsaEConnReset
	}
	return false
}
