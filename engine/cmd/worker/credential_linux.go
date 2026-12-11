package main

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var secretID = regexp.MustCompile(`^secret-service:[0-9a-f]{32}$`)

func unprotectKey(reference, provider string) (string, error) {
	if !secretID.MatchString(reference) {
		return "", errors.New("invalid Secret Service reference")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "secret-tool", "lookup", "application", "Overhead", "provider", provider, "credential", reference).Output()
	defer clear(out)
	if err != nil || len(out) > 8192 || !utf8.Valid(out) || strings.TrimSpace(string(out)) == "" {
		return "", errors.New("credential unavailable")
	}
	return strings.TrimSpace(string(out)), nil
}
