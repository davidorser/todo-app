package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

const (
	minPassword = 10   // characters
	maxPassword = 1000 // bytes
)

// Each check uses about 19 MB of memory on purpose, to slow down guessing.
// This lock makes them take turns, so many at once can't use up the memory.
var passwordLock sync.Mutex

// scramble turns a password into bytes that can't be turned back into it. The
// salt is random, so two people with the same password get different bytes.
func scramble(password string, salt []byte) []byte {
	passwordLock.Lock()
	defer passwordLock.Unlock()
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}

// hashPassword makes the text kept in the database: "salt:scrambled".
func hashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	scrambled := scramble(password, salt)
	return base64.RawStdEncoding.EncodeToString(salt) + ":" + base64.RawStdEncoding.EncodeToString(scrambled)
}

func passwordMatches(password, stored string) bool {
	saltText, scrambledText, _ := strings.Cut(stored, ":")
	salt, err := base64.RawStdEncoding.DecodeString(saltText)
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(scrambledText)
	if err != nil {
		return false
	}
	// This compare always takes the same time, so it gives no hints.
	return subtle.ConstantTimeCompare(scramble(password, salt), want) == 1
}
