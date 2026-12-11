package pki

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
)

func (identity *Identity) PEM() (certPEM, keyPEM []byte, err error) {
	if err := validateIdentity(identity); err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(identity.PrivateKey)
	if err != nil {
		return nil, nil, fmt.Errorf("pki: marshal private key: %w", err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: identity.Certificate.Raw})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}

func ParseCertificate(certPEM []byte) (*x509.Certificate, error) {
	block, err := decodePEM(certPEM)
	if err != nil {
		return nil, err
	}
	if block.Type != "CERTIFICATE" {
		return nil, errors.New("pki: expected CERTIFICATE PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("pki: parse certificate: %w", err)
	}
	return cert, nil
}

func ParseCA(certPEM []byte) (*x509.Certificate, error) {
	cert, err := ParseCertificate(certPEM)
	if err != nil {
		return nil, err
	}
	if err := validateCA(cert); err != nil {
		return nil, err
	}
	return cert, nil
}

func ParseIdentity(certPEM, keyPEM []byte) (*Identity, error) {
	cert, err := ParseCertificate(certPEM)
	if err != nil {
		return nil, err
	}
	key, err := parsePrivateKey(keyPEM)
	if err != nil {
		return nil, err
	}
	identity := &Identity{Certificate: cert, PrivateKey: key}
	if err := validateIdentity(identity); err != nil {
		return nil, err
	}
	return identity, nil
}

func parsePrivateKey(keyPEM []byte) (*ecdsa.PrivateKey, error) {
	block, err := decodePEM(keyPEM)
	if err != nil {
		return nil, err
	}
	var key any
	switch block.Type {
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(block.Bytes)
	default:
		return nil, errors.New("pki: expected PRIVATE KEY or EC PRIVATE KEY PEM block")
	}
	if err != nil {
		return nil, fmt.Errorf("pki: parse private key: %w", err)
	}
	ecdsaKey, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("pki: private key must be ECDSA")
	}
	return ecdsaKey, nil
}

func decodePEM(data []byte) (*pem.Block, error) {
	data = bytes.TrimSpace(data)
	block, rest := pem.Decode(data)
	if block == nil || !bytes.HasPrefix(data, []byte("-----BEGIN ")) || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("pki: expected exactly one PEM block")
	}
	return block, nil
}
