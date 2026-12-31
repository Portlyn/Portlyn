package webterm

import (
	"crypto/rand"
	"crypto/rsa"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestHostCertificatesAreNotTheHostKey(t *testing.T) {
	authority, _ := newSigner(t)
	hostKey, _ := newSigner(t)
	// Every connection meets a renewed certificate.
	address := listen(t, func(conn net.Conn) {
		certificate := &ssh.Certificate{Key: hostKey.PublicKey(), CertType: ssh.HostCert, ValidPrincipals: []string{"box"}, ValidBefore: ssh.CertTimeInfinity}
		if err := certificate.SignCert(rand.Reader, authority); err != nil {
			t.Error(err)
			return
		}
		certified, err := ssh.NewCertSigner(certificate, hostKey)
		if err != nil {
			t.Error(err)
			return
		}
		config := &ssh.ServerConfig{}
		withPassword(config)
		config.AddHostKey(certified)
		config.AddHostKey(hostKey)
		serveSSH(conn, config)
	})
	h := newHub(t, "ssh://"+address, Options{})
	p := h.open(t)
	p.say(start())
	if shown := p.expect("host_key")["fingerprint"]; shown != ssh.FingerprintSHA256(hostKey.PublicKey()) {
		t.Fatalf("shows %v, the machine has another key", shown)
	}
	p.say(trust())
	p.expect("connected")
	again := h.open(t)
	again.say(start())
	again.expect("connected")
}

func TestOldServersKeepTheirHostKey(t *testing.T) {
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	old, err := ssh.NewSignerWithAlgorithms(signer.(ssh.AlgorithmSigner), []string{ssh.KeyAlgoRSA})
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{}
	withPassword(config)
	config.AddHostKey(old)
	h := newHub(t, "ssh://"+listen(t, func(conn net.Conn) { serveSSH(conn, config) }), Options{})
	h.signedIn(t)
	again := h.open(t)
	again.say(start())
	again.expect("connected")
}
