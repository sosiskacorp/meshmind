package crypto

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestE2EERoundTripAndTamperRejection(t *testing.T) {
	alice, err := NewIdentity()
	if err != nil {
		t.Fatalf("alice NewIdentity failed: %v", err)
	}
	bob, err := NewIdentity()
	if err != nil {
		t.Fatalf("bob NewIdentity failed: %v", err)
	}

	msg := []byte("Секретный RAG-запрос для GPU-узла в LAN: Qwen3.5")
	cipherB64, err := alice.EncryptForPeer(bob.PublicB64, msg)
	if err != nil {
		t.Fatalf("EncryptForPeer failed: %v", err)
	}

	plain, err := bob.DecryptFromPeer(alice.PublicB64, cipherB64)
	if err != nil {
		t.Fatalf("DecryptFromPeer failed: %v", err)
	}
	if !bytes.Equal(plain, msg) {
		t.Fatalf("plaintext mismatch: got %q, want %q", plain, msg)
	}

	// Tamper one byte in ciphertext
	raw, _ := base64.StdEncoding.DecodeString(cipherB64)
	raw[len(raw)-1] ^= 0xFF
	tamperedB64 := base64.StdEncoding.EncodeToString(raw)
	if _, err := bob.DecryptFromPeer(alice.PublicB64, tamperedB64); err == nil {
		t.Fatal("expected authentication error on tampered ciphertext, got nil")
	}
}
