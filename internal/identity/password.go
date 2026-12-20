package identity

import (
	"crypto/sha256"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

func Derive(pass string, salt []byte) []byte {
	return argon2.IDKey([]byte(pass), salt, 2, 19456, 1, 32)
}
func Normalize(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func Digest(s string) []byte    { d := sha256.Sum256([]byte(s)); return d[:] }
func ValidPassword(p, email string) bool {
	x := Normalize(p)
	if !utf8.ValidString(p) || utf8.RuneCountInString(p) < 15 || len(p) > 512 || x == "" || x == email || x == strings.Split(email, "@")[0] {
		return false
	}
	switch x {
	case "123456789012345", "1234567890123456", "passwordpassword", "qwertyuiopasdfgh", "senha1234567890":
		return false
	}
	for n := 1; n <= 8 && n <= len(x)/2; n++ {
		if strings.Repeat(x[:n], len(x)/n) == x {
			return false
		}
	}
	return true
}
