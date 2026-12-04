//go:build !windows

package main

import "errors"

func unprotectKey(string) (string, error) {
	return "", errors.New("Windows user credentials require Windows")
}
