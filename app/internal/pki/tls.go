package pki

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
)

func ServerTLSConfig(caPEM, certPEM, keyPEM []byte, allow func(string) bool) (*tls.Config, error) {
	if allow == nil {
		return nil, errors.New("pki: client authorization callback is required")
	}
	config, roots, err := tlsConfig(caPEM, certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	config.ClientCAs = roots
	config.ClientAuth = tls.RequireAndVerifyClientCert
	config.VerifyConnection = func(state tls.ConnectionState) error {
		if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
			return errors.New("pki: verified client certificate is required")
		}
		if !allow(Fingerprint(state.PeerCertificates[0])) {
			return errors.New("pki: client certificate is not allowed")
		}
		return nil
	}
	return config, nil
}

func ClientTLSConfig(caPEM, certPEM, keyPEM []byte) (*tls.Config, error) {
	config, roots, err := tlsConfig(caPEM, certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	config.RootCAs = roots
	config.ServerName = GatewayName
	return config, nil
}

func tlsConfig(caPEM, certPEM, keyPEM []byte) (*tls.Config, *x509.CertPool, error) {
	ca, err := ParseCA(caPEM)
	if err != nil {
		return nil, nil, err
	}
	identity, err := ParseIdentity(certPEM, keyPEM)
	if err != nil {
		return nil, nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	cert := tls.Certificate{
		Certificate: [][]byte{identity.Certificate.Raw},
		PrivateKey:  identity.PrivateKey,
		Leaf:        identity.Certificate,
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		MaxVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
	}, roots, nil
}
