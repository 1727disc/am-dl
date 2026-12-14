package wv

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"google.golang.org/protobuf/proto"
)

func TestDefaultDeviceLoadsLocalFiles(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	clientID, err := proto.Marshal(&ClientIdentification{Type: ClientIdentification_KEYBOX.Enum()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keyPath, idPath := filepath.Join(dir, "device.pem"), filepath.Join(dir, "client.bin")
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if err := os.WriteFile(keyPath, keyPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(idPath, clientID, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMDL_WIDEVINE_KEY_FILE", keyPath)
	t.Setenv("AMDL_WIDEVINE_CLIENT_ID_FILE", idPath)
	device, err := DefaultDevice()
	if err != nil {
		t.Fatal(err)
	}
	if device.PrivateKey.N.Cmp(key.N) != 0 || string(device.ClientID) != string(clientID) {
		t.Fatal("unexpected device loaded")
	}
}

func TestDefaultDeviceRequiresBothPaths(t *testing.T) {
	t.Setenv("AMDL_WIDEVINE_KEY_FILE", "")
	t.Setenv("AMDL_WIDEVINE_CLIENT_ID_FILE", "")
	if _, err := DefaultDevice(); err == nil {
		t.Fatal("expected missing credential error")
	}
}
