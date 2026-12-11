//go:build !windows && !linux

package main

import "errors"

func unprotectKey(string, string) (string, error) {
	return "", errors.New("Windows user credentials require Windows")
}
