package auth

import "testing"

func TestForeignCredentialsAreNotParsedAsTokens(t *testing.T) {
	service := &Service{jwtSigningSecret: []byte("secret")}
	if allocs := testing.AllocsPerRun(100, func() { service.IsPortlynCredential("word") }); allocs != 0 {
		t.Fatalf("a header full of words costs %v allocations for each of them", allocs)
	}
}
