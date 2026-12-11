package main

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

type dataBlob struct {
	size uint32
	data *byte
}

var unprotect = syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "crypt32.dll")).NewProc("CryptUnprotectData")

func unprotectKey(encoded, _ string) (string, error) {
	cipher, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(cipher) == 0 || len(cipher) > 1<<20 {
		return "", errors.New("invalid credential")
	}
	in := dataBlob{uint32(len(cipher)), &cipher[0]}
	var out dataBlob
	ok, _, err := unprotect.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if ok == 0 {
		return "", err
	}
	defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(out.data)))
	plain := unsafe.Slice(out.data, out.size)
	defer clear(plain)
	if len(plain) == 0 || !utf8.Valid(plain) {
		return "", errors.New("invalid credential")
	}
	return string(plain), nil
}
