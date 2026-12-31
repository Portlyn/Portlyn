package proxy

import "golang.org/x/crypto/bcrypt"

// cheapHash keeps the tests fast. Real passwords get auth.HashPassword.
func cheapHash(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	return string(hash), err
}
