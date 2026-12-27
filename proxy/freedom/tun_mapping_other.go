//go:build !windows

package freedom

func isTransientUDPReadError(error) bool {
	return false
}
