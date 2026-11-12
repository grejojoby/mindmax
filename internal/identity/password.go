package identity

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"unicode/utf8"
)

const passwordIterations = 600000

func validPassword(password string) bool {
	n := utf8.RuneCountInString(password)
	return utf8.ValidString(password) && len(password) <= 512 && n >= 15 && n <= 128
}
func hashPassword(password string) ([]byte, []byte, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, nil, err
	}
	hash, err := pbkdf2.Key(sha256.New, password, salt, passwordIterations, 32)
	return salt, hash, err
}
func checkPassword(password string, salt, hash []byte) bool {
	return checkPasswordIterations(password, salt, hash, passwordIterations)
}
func checkPasswordIterations(password string, salt, hash []byte, iterations int) bool {
	if iterations < passwordIterations || iterations > 10000000 || len(salt) != 16 || len(hash) != 32 {
		return false
	}
	actual, err := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	return err == nil && subtle.ConstantTimeCompare(actual, hash) == 1
}
