package wv

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
)

// Device is the identity a CDM presents to a license server: the device RSA
// private key and its serialized ClientIdentification blob.
type Device struct {
	PrivateKey *rsa.PrivateKey
	ClientID   []byte
}

// NewDevice parses a PKCS#1 PEM private key and a serialized
// ClientIdentification blob into a Device.
func NewDevice(privateKeyPEM []byte, clientID []byte) (*Device, error) {
	block, _ := pem.Decode(privateKeyPEM)
	if block == nil || block.Type != "RSA PRIVATE KEY" {
		return nil, errors.New("failed to decode device private key")
	}
	privateKey, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse device private key: %w", err)
	}
	if len(clientID) == 0 {
		return nil, errors.New("empty device client ID")
	}
	return &Device{PrivateKey: privateKey, ClientID: clientID}, nil
}

// LoadDevice reads a device from a PEM private key file and a raw client ID
// blob file (the usual device_private_key / device_client_id_blob pair).
func LoadDevice(privateKeyPath string, clientIDPath string) (*Device, error) {
	privateKeyPEM, err := os.ReadFile(privateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("read device private key: %w", err)
	}
	clientID, err := os.ReadFile(clientIDPath)
	if err != nil {
		return nil, fmt.Errorf("read device client ID: %w", err)
	}
	return NewDevice(privateKeyPEM, clientID)
}

// DefaultDevice loads credentials supplied locally by the user. It never falls
// back to an embedded identity.
func DefaultDevice() (*Device, error) {
	keyPath := os.Getenv("AMDL_WIDEVINE_KEY_FILE")
	clientPath := os.Getenv("AMDL_WIDEVINE_CLIENT_ID_FILE")
	if keyPath == "" || clientPath == "" {
		return nil, errors.New("set AMDL_WIDEVINE_KEY_FILE and AMDL_WIDEVINE_CLIENT_ID_FILE to your local device credentials")
	}
	return LoadDevice(keyPath, clientPath)
}
