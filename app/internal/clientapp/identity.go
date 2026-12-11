package clientapp

import (
	"crypto/x509"
	"errors"
	"fmt"

	"icontext/internal/config"
	"icontext/internal/pki"
)

func validate(settings config.Client) error {
	if err := config.ValidateClient(settings); err != nil {
		return err
	}
	if settings.ServerID == "" && settings.CACertPEM == "" && settings.ClientCertPEM == "" && settings.ClientKeyPEM == "" {
		return nil
	}
	ca, err := pki.ParseCA([]byte(settings.CACertPEM))
	if err != nil {
		return fmt.Errorf("clientapp: load CA: %w", err)
	}
	if settings.ServerID != pki.ServerID(ca) {
		return errors.New("clientapp: server ID does not match CA")
	}
	client, err := pki.ParseIdentity([]byte(settings.ClientCertPEM), []byte(settings.ClientKeyPEM))
	if err != nil {
		return fmt.Errorf("clientapp: load identity: %w", err)
	}
	if client.Certificate.IsCA {
		return errors.New("clientapp: client certificate must not be a CA")
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	_, err = client.Certificate.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	if err != nil {
		return fmt.Errorf("clientapp: verify identity: %w", err)
	}
	return nil
}
