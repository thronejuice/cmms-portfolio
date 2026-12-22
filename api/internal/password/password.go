// Package password hashes passwords with argon2id.
package password

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	MinLength = 10
	MaxLength = 128

	memoryKiB = 19 * 1024
	passes    = 2
	threads   = 1
	keyLen    = 32
)

// Hashing is memory-hard on purpose, so cap how many run at once.
var slots = make(chan struct{}, 8)

// dummy is checked when the account does not exist, so the reply takes as long as for a real one.
var dummy = Hash("no such account")

func Valid(p string) bool {
	n := utf8.RuneCountInString(p)
	return n >= MinLength && n <= MaxLength
}

func Hash(p string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // never fails: the runtime aborts if the system has no randomness
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, memoryKiB, passes, threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(derive(p, salt, memoryKiB, passes, threads, keyLen)))
}

// Verify reports whether p matches hash. An empty hash never matches but costs the same.
func Verify(p, hash string) bool {
	known := hash != ""
	if !known {
		hash = dummy
	}
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var th uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &th); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare(want, derive(p, salt, m, t, th, uint32(len(want)))) == 1 && known
}

// Temporary makes a one-time password that the user must replace at first sign-in.
func Temporary() string { return rand.Text()[:16] }

func derive(p string, salt []byte, m, t uint32, th uint8, n uint32) []byte {
	slots <- struct{}{}
	defer func() { <-slots }()
	return argon2.IDKey([]byte(p), salt, t, m, th, n)
}
