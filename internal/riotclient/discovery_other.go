//go:build !windows

package riotclient

import "time"

func discoverWindowsCmdLine(timeout time.Duration) (*LCUAuth, error) {
	return nil, ErrLCUNotFound
}
