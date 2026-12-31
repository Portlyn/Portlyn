package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"testing"

	"portlyn/internal/domain"
)

const testOrigin = "https://portlyn.example"

// authenticator is a passkey in software, with just enough CBOR for one key.
type authenticator struct {
	key  *ecdsa.PrivateKey
	id   []byte
	uses byte
}

func newAuthenticator(t *testing.T) *authenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := make([]byte, 32)
	_, _ = rand.Read(id)
	return &authenticator{key: key, id: id}
}

func encoded(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

func (a *authenticator) clientData(kind, challenge string) []byte {
	raw, _ := json.Marshal(map[string]any{"type": kind, "challenge": challenge, "origin": testOrigin})
	return raw
}

func (a *authenticator) data(flags byte, attested []byte) []byte {
	site := sha256.Sum256([]byte("portlyn.example"))
	out := append(site[:], flags)
	a.uses++
	return append(append(out, 0, 0, 0, a.uses), attested...)
}

func (a *authenticator) register(t *testing.T, challenge string) *http.Request {
	t.Helper()
	point, err := a.key.PublicKey.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	public := []byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}
	public = append(append(public, point[1:33]...), 0x22, 0x58, 0x20)
	public = append(public, point[33:]...)
	attested := binary.BigEndian.AppendUint16(make([]byte, 16), uint16(len(a.id)))
	data := a.data(0x45, append(append(attested, a.id...), public...))

	object := append([]byte{0xa3, 0x63}, "fmt"...)
	object = append(append(object, 0x64), "none"...)
	object = append(append(object, 0x67), "attStmt"...)
	object = append(append(object, 0xa0, 0x68), "authData"...)
	object = append(object, 0x58, byte(len(data)))
	object = append(object, data...)
	return a.request(t, map[string]any{
		"clientDataJSON": encoded(a.clientData("webauthn.create", challenge)), "attestationObject": encoded(object),
	})
}

func (a *authenticator) assert(t *testing.T, challenge, handle string) *http.Request {
	t.Helper()
	client := a.clientData("webauthn.get", challenge)
	data := a.data(0x05, nil)
	sum := sha256.Sum256(client)
	signed := sha256.Sum256(append(append([]byte{}, data...), sum[:]...))
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, signed[:])
	if err != nil {
		t.Fatal(err)
	}
	return a.request(t, map[string]any{
		"clientDataJSON": encoded(client), "authenticatorData": encoded(data), "signature": encoded(signature), "userHandle": encoded([]byte(handle)),
	})
}

func (a *authenticator) request(t *testing.T, response map[string]any) *http.Request {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"id": encoded(a.id), "rawId": encoded(a.id), "type": "public-key", "response": response})
	out, err := ParseClientResponseRequest(string(body))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAPasskeyFromAnInvitationSignsIn(t *testing.T) {
	ctx := context.Background()
	credentials, reader := &stubCredentialStore{}, &stubUserReader{}
	service := NewWebAuthnService(credentials, reader)
	service.Configure("Portlyn", testOrigin)
	device := newAuthenticator(t)

	begin, err := service.BeginInvited("lena@example.com", "Lena")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.FinishRegistration(ctx, begin.SessionID, "", device.register(t, begin.Options.Response.Challenge.String())); err == nil {
		t.Fatal("a passkey for an invitation was added to an account")
	}
	if begin, err = service.BeginInvited("lena@example.com", "Lena"); err != nil {
		t.Fatal(err)
	}
	credential, handle, err := service.FinishInvited(begin.SessionID, "lena@example.com", device.register(t, begin.Options.Response.Challenge.String()))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.FinishInvited(begin.SessionID, "lena@example.com", device.register(t, begin.Options.Response.Challenge.String())); err == nil {
		t.Fatal("the same challenge works twice")
	}

	reader.user = &domain.User{ID: 42, Email: "lena@example.com", WebAuthnHandle: handle}
	credential.UserID = 42
	_ = credentials.Create(ctx, credential)
	login, err := service.BeginLogin(ctx, 42)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := service.FinishLogin(ctx, login.SessionID, device.assert(t, login.Options.Response.Challenge.String(), handle)); err != nil || id != 42 {
		t.Fatalf("%d, %v", id, err)
	}
}
