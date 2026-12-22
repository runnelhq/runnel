//go:build !windows

package project

// retry runs fn once; only Windows needs to try again (retry_windows.go).
func retry(fn func() error) error { return fn() }
