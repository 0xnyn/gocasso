//go:build windows

package tfexec

import "testing"

func alive(t *testing.T, _ string) bool {
	t.Skip("not implemented")
	return false
}
