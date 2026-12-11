package pki_test

import (
	"bytes"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"icontext/internal/pki"
)

func TestCertificateProperties(t *testing.T) {
	ca := newCA(t)
	server := newServer(t, ca)
	client := newClient(t, ca, "laptop-1")
	if ca.PrivateKey.Curve != elliptic.P256() || !ca.Certificate.IsCA {
		t.Fatal("CA must use ECDSA P-256 and be a CA")
	}
	assertExpiry(t, ca.Certificate, 20)
	assertExpiry(t, server.Certificate, 5)
	if err := server.Certificate.VerifyHostname(pki.GatewayName); err != nil {
		t.Fatal(err)
	}
	if client.Certificate.Subject.CommonName != "laptop-1" {
		t.Fatal("client common name differs")
	}
	for _, identity := range []*pki.Identity{server, client} {
		if err := identity.Certificate.CheckSignatureFrom(ca.Certificate); err != nil {
			t.Fatal(err)
		}
		if identity.Certificate.IsCA || identity.Certificate.SerialNumber.Sign() <= 0 {
			t.Fatal("invalid leaf certificate properties")
		}
	}
	if server.Certificate.SerialNumber.Cmp(client.Certificate.SerialNumber) == 0 {
		t.Fatal("certificates share a serial number")
	}
}

func TestPEMRoundTripAndStableServerID(t *testing.T) {
	ca := newCA(t)
	for _, identity := range []*pki.Identity{ca, newServer(t, ca), newClient(t, ca, "desktop")} {
		certPEM, keyPEM := pemBytes(t, identity)
		loaded, err := pki.ParseIdentity(certPEM, keyPEM)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(loaded.Certificate.Raw, identity.Certificate.Raw) || !loaded.PrivateKey.Equal(identity.PrivateKey) {
			t.Fatal("PEM round trip changed identity")
		}
		loadedCert, loadedKey := pemBytes(t, loaded)
		if !bytes.Equal(certPEM, loadedCert) || !bytes.Equal(keyPEM, loadedKey) {
			t.Fatal("PEM encoding is not stable")
		}
	}
	certPEM, _ := pemBytes(t, ca)
	loadedCA, err := pki.ParseCA(certPEM)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(ca.Certificate.Raw)
	want := hex.EncodeToString(hash[:])
	if got := pki.Fingerprint(loadedCA); got != want || got != strings.ToLower(got) {
		t.Fatalf("fingerprint = %q; want %q", got, want)
	}
	if pki.ServerID(loadedCA) != want[:16] || pki.ServerID(ca.Certificate) != want[:16] {
		t.Fatal("server ID changed after PEM reload")
	}
}

func TestInvalidPEMAndKeyRejected(t *testing.T) {
	ca := newCA(t)
	cert, key := pemBytes(t, ca)
	_, otherKey := pemBytes(t, newCA(t))
	for _, invalid := range [][]byte{nil, []byte("not PEM"), append(bytes.Clone(cert), cert...), append(bytes.Clone(cert), 'x')} {
		if _, err := pki.ParseCertificate(invalid); err == nil {
			t.Fatal("invalid certificate PEM accepted")
		}
	}
	if _, err := pki.ParseIdentity(cert, otherKey); err == nil {
		t.Fatal("mismatched private key accepted")
	}
	if _, err := pki.ParseIdentity(cert, []byte("invalid key")); err == nil {
		t.Fatal("invalid private key accepted")
	}
	if _, err := pki.ParseCertificate(key); err == nil {
		t.Fatal("private key accepted as certificate")
	}
	leaf, _ := pemBytes(t, newClient(t, ca, "leaf"))
	if _, err := pki.ParseCA(leaf); err == nil {
		t.Fatal("leaf accepted as CA")
	}
}

func TestPairedClientTLSHandshake(t *testing.T) {
	ca := newCA(t)
	client := newClient(t, ca, "paired")
	called := false
	serverTLS := serverConfig(t, ca, newServer(t, ca), func(fingerprint string) bool {
		called = true
		return fingerprint == pki.Fingerprint(client.Certificate)
	})
	clientTLS := clientConfig(t, ca, client)
	assertTLSSettings(t, serverTLS, clientTLS)
	serverErr, clientErr, version := handshake(t, serverTLS, clientTLS)
	if serverErr != nil || clientErr != nil || !called || version != tls.VersionTLS13 {
		t.Fatalf("handshake: server=%v client=%v authorized=%v version=%x", serverErr, clientErr, called, version)
	}
}

func TestTLSRejectsForeignClientCA(t *testing.T) {
	ca := newCA(t)
	foreignClient := newClient(t, newCA(t), "foreign")
	called := false
	serverTLS := serverConfig(t, ca, newServer(t, ca), func(string) bool {
		called = true
		return true
	})
	serverErr, clientErr, _ := handshake(t, serverTLS, clientConfig(t, ca, foreignClient))
	if serverErr == nil || clientErr == nil || called {
		t.Fatalf("foreign CA: server=%v client=%v authorization called=%v", serverErr, clientErr, called)
	}
}

func TestTLSRejectsDeniedClient(t *testing.T) {
	ca := newCA(t)
	client := newClient(t, ca, "denied")
	called := false
	serverTLS := serverConfig(t, ca, newServer(t, ca), func(fingerprint string) bool {
		called = fingerprint == pki.Fingerprint(client.Certificate)
		return false
	})
	serverErr, clientErr, _ := handshake(t, serverTLS, clientConfig(t, ca, client))
	if serverErr == nil || clientErr == nil || !called {
		t.Fatalf("denied client: server=%v client=%v authorization called=%v", serverErr, clientErr, called)
	}
}

func TestTLSRejectsWrongServerCA(t *testing.T) {
	trustedCA, fakeCA := newCA(t), newCA(t)
	client := newClient(t, trustedCA, "paired")
	serverTLS := serverConfig(t, fakeCA, newServer(t, fakeCA), func(string) bool { return true })
	serverErr, clientErr, _ := handshake(t, serverTLS, clientConfig(t, trustedCA, client))
	if serverErr == nil || clientErr == nil {
		t.Fatalf("fake server: server=%v client=%v", serverErr, clientErr)
	}
}

func TestTLSRejectsMissingCertificateAndTLS12(t *testing.T) {
	ca := newCA(t)
	serverTLS := serverConfig(t, ca, newServer(t, ca), func(string) bool { return true })
	base := clientConfig(t, ca, newClient(t, ca, "paired"))
	t.Run("missing client certificate", func(t *testing.T) {
		clientTLS := base.Clone()
		clientTLS.Certificates = nil
		serverErr, clientErr, _ := handshake(t, serverTLS, clientTLS)
		if serverErr == nil || clientErr == nil {
			t.Fatalf("missing certificate: server=%v client=%v", serverErr, clientErr)
		}
	})
	t.Run("TLS 1.2", func(t *testing.T) {
		clientTLS := base.Clone()
		clientTLS.MinVersion, clientTLS.MaxVersion = tls.VersionTLS12, tls.VersionTLS12
		serverErr, clientErr, _ := handshake(t, serverTLS, clientTLS)
		if serverErr == nil || clientErr == nil {
			t.Fatalf("TLS 1.2: server=%v client=%v", serverErr, clientErr)
		}
	})
}

func TestServerTLSRequiresAuthorizationHook(t *testing.T) {
	ca := newCA(t)
	caPEM, _ := pemBytes(t, ca)
	certPEM, keyPEM := pemBytes(t, newServer(t, ca))
	if _, err := pki.ServerTLSConfig(caPEM, certPEM, keyPEM, nil); err == nil {
		t.Fatal("nil authorization callback accepted")
	}
}

func handshake(t *testing.T, serverConfig, clientConfig *tls.Config) (error, error, uint16) {
	t.Helper()
	serverRaw, clientRaw := net.Pipe()
	defer serverRaw.Close()
	defer clientRaw.Close()
	deadline := time.Now().Add(5 * time.Second)
	if err := serverRaw.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	if err := clientRaw.SetDeadline(deadline); err != nil {
		t.Fatal(err)
	}
	server, client := tls.Server(serverRaw, serverConfig), tls.Client(clientRaw, clientConfig)
	serverDone := make(chan error, 1)
	go func() {
		err := server.Handshake()
		if err == nil {
			_, err = server.Write([]byte{42})
		}
		serverRaw.Close()
		serverDone <- err
	}()
	clientErr := client.Handshake()
	if clientErr == nil {
		var message [1]byte
		_, clientErr = io.ReadFull(client, message[:])
	}
	clientRaw.Close()
	return <-serverDone, clientErr, client.ConnectionState().Version
}

func assertTLSSettings(t *testing.T, server, client *tls.Config) {
	t.Helper()
	if server.ClientAuth != tls.RequireAndVerifyClientCert || server.VerifyConnection == nil {
		t.Fatal("server must verify and authorize client certificates")
	}
	if client.ServerName != pki.GatewayName || client.InsecureSkipVerify {
		t.Fatal("client must verify the gateway name")
	}
	if len(server.ClientCAs.Subjects()) != 1 || len(client.RootCAs.Subjects()) != 1 {
		t.Fatal("TLS configs must trust only the supplied CA")
	}
	for _, config := range []*tls.Config{server, client} {
		if config.MinVersion != tls.VersionTLS13 || config.MaxVersion != tls.VersionTLS13 || len(config.Certificates) != 1 {
			t.Fatal("TLS config must use TLS 1.3 and its own certificate")
		}
	}
}

func serverConfig(t *testing.T, ca, identity *pki.Identity, allow func(string) bool) *tls.Config {
	t.Helper()
	caPEM, _ := pemBytes(t, ca)
	certPEM, keyPEM := pemBytes(t, identity)
	config, err := pki.ServerTLSConfig(caPEM, certPEM, keyPEM, allow)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func clientConfig(t *testing.T, ca, identity *pki.Identity) *tls.Config {
	t.Helper()
	caPEM, _ := pemBytes(t, ca)
	certPEM, keyPEM := pemBytes(t, identity)
	config, err := pki.ClientTLSConfig(caPEM, certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func newCA(t *testing.T) *pki.Identity {
	t.Helper()
	ca, err := pki.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

func newServer(t *testing.T, ca *pki.Identity) *pki.Identity {
	t.Helper()
	server, err := pki.NewServer(ca)
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func newClient(t *testing.T, ca *pki.Identity, name string) *pki.Identity {
	t.Helper()
	client, err := pki.NewClient(ca, name)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func pemBytes(t *testing.T, identity *pki.Identity) ([]byte, []byte) {
	t.Helper()
	cert, key, err := identity.PEM()
	if err != nil {
		t.Fatal(err)
	}
	return cert, key
}

func assertExpiry(t *testing.T, cert *x509.Certificate, years int) {
	t.Helper()
	want := time.Now().UTC().AddDate(years, 0, 0)
	if difference := want.Sub(cert.NotAfter); difference < 0 || difference > time.Minute {
		t.Fatalf("certificate expiration %v differs from %v", cert.NotAfter, want)
	}
}
