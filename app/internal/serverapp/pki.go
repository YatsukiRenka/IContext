package serverapp

import (
	"crypto/x509"
	"errors"
	"fmt"

	"icontext/internal/config"
	"icontext/internal/pki"
)

func loadIdentity(settings *config.Server) (*pki.Identity, bool, error) {
	created := settings.PKI == (config.ServerPKI{})
	if created {
		if err := createIdentity(settings); err != nil {
			return nil, false, err
		}
	}
	ca, err := pki.ParseIdentity([]byte(settings.PKI.CACertPEM), []byte(settings.PKI.CAKeyPEM))
	if err != nil {
		return nil, false, fmt.Errorf("serverapp: load CA identity: %w", err)
	}
	if _, err := pki.ParseCA([]byte(settings.PKI.CACertPEM)); err != nil {
		return nil, false, err
	}
	if err := verifyServer(settings.PKI, ca.Certificate); err != nil {
		return nil, false, err
	}
	return ca, created, nil
}

func createIdentity(settings *config.Server) error {
	ca, err := pki.NewCA()
	if err != nil {
		return err
	}
	server, err := pki.NewServer(ca)
	if err != nil {
		return err
	}
	caCert, caKey, err := ca.PEM()
	if err != nil {
		return err
	}
	serverCert, serverKey, err := server.PEM()
	if err != nil {
		return err
	}
	settings.PKI = config.ServerPKI{CACertPEM: string(caCert), CAKeyPEM: string(caKey), ServerCertPEM: string(serverCert), ServerKeyPEM: string(serverKey)}
	return nil
}

func verifyServer(settings config.ServerPKI, ca *x509.Certificate) error {
	server, err := pki.ParseIdentity([]byte(settings.ServerCertPEM), []byte(settings.ServerKeyPEM))
	if err != nil {
		return fmt.Errorf("serverapp: load server identity: %w", err)
	}
	if server.Certificate.IsCA {
		return errors.New("serverapp: server certificate must not be a CA")
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	_, err = server.Certificate.Verify(x509.VerifyOptions{Roots: roots, DNSName: pki.GatewayName, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}})
	if err != nil {
		return fmt.Errorf("serverapp: verify server identity: %w", err)
	}
	return nil
}
