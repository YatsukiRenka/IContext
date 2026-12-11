package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"time"
)

const GatewayName = "icontext-gateway"

type Identity struct {
	Certificate *x509.Certificate
	PrivateKey  *ecdsa.PrivateKey
}

func NewCA() (*Identity, error) {
	now := time.Now().UTC()
	template := &x509.Certificate{
		Subject:               pkix.Name{CommonName: "IContext CA"},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(20, 0, 0),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		MaxPathLenZero:        true,
	}
	return createIdentity(template, nil)
}

func NewServer(ca *Identity) (*Identity, error) {
	template := leafTemplate(GatewayName, x509.ExtKeyUsageServerAuth)
	template.DNSNames = []string{GatewayName}
	return issue(ca, template)
}

func NewClient(ca *Identity, name string) (*Identity, error) {
	if name == "" {
		return nil, errors.New("pki: client name is required")
	}
	return issue(ca, leafTemplate(name, x509.ExtKeyUsageClientAuth))
}

func Fingerprint(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	hash := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(hash[:])
}

func ServerID(ca *x509.Certificate) string {
	fingerprint := Fingerprint(ca)
	if fingerprint == "" {
		return ""
	}
	return fingerprint[:16]
}

func leafTemplate(name string, usage x509.ExtKeyUsage) *x509.Certificate {
	now := time.Now().UTC()
	return &x509.Certificate{
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.AddDate(5, 0, 0),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{usage},
	}
}

func issue(ca *Identity, template *x509.Certificate) (*Identity, error) {
	if err := validateIdentity(ca); err != nil {
		return nil, err
	}
	if err := validateCA(ca.Certificate); err != nil {
		return nil, err
	}
	now := time.Now()
	if now.Before(ca.Certificate.NotBefore) || !now.Before(ca.Certificate.NotAfter) {
		return nil, errors.New("pki: CA is not currently valid")
	}
	if template.NotAfter.After(ca.Certificate.NotAfter) {
		template.NotAfter = ca.Certificate.NotAfter
	}
	return createIdentity(template, ca)
}

func createIdentity(template *x509.Certificate, ca *Identity) (*Identity, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("pki: generate key: %w", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("pki: generate serial: %w", err)
	}
	template.SerialNumber = serial.Add(serial, big.NewInt(1))
	parent, signer := template, key
	if ca != nil {
		parent, signer = ca.Certificate, ca.PrivateKey
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, signer)
	if err != nil {
		return nil, fmt.Errorf("pki: sign certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, fmt.Errorf("pki: parse new certificate: %w", err)
	}
	return &Identity{Certificate: cert, PrivateKey: key}, nil
}

func validateIdentity(identity *Identity) error {
	if identity == nil || identity.Certificate == nil || identity.PrivateKey == nil {
		return errors.New("pki: certificate and private key are required")
	}
	if !identity.PrivateKey.PublicKey.Equal(identity.Certificate.PublicKey) {
		return errors.New("pki: certificate and private key do not match")
	}
	return nil
}

func validateCA(cert *x509.Certificate) error {
	if !cert.IsCA || !cert.BasicConstraintsValid || cert.KeyUsage&x509.KeyUsageCertSign == 0 {
		return errors.New("pki: certificate is not a signing CA")
	}
	if err := cert.CheckSignatureFrom(cert); err != nil {
		return fmt.Errorf("pki: CA is not self-signed: %w", err)
	}
	return nil
}
