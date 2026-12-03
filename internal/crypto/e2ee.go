package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Identity holds the local node's X25519 keypair and human-readable fingerprint.
type Identity struct {
	PrivateKey  *ecdh.PrivateKey
	PublicKey   *ecdh.PublicKey
	PublicB64   string
	Fingerprint string
}

// NewIdentity generates a fresh X25519 keypair for LAN E2EE sessions.
func NewIdentity() (*Identity, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate x25519 key: %w", err)
	}
	pub := priv.PublicKey()
	rawPub := pub.Bytes()
	sum := sha256.Sum256(rawPub)
	hexStr := strings.ToUpper(hex.EncodeToString(sum[:8]))
	fp := fmt.Sprintf("%s-%s-%s-%s", hexStr[0:4], hexStr[4:8], hexStr[8:12], hexStr[12:16])

	return &Identity{
		PrivateKey:  priv,
		PublicKey:   pub,
		PublicB64:   base64.StdEncoding.EncodeToString(rawPub),
		Fingerprint: fp,
	}, nil
}

// DeriveSharedKey computes a 32-byte AES-256 key via X25519 ECDH + SHA-256 domain separation.
func (id *Identity) DeriveSharedKey(peerPubB64 string) ([]byte, error) {
	rawPeer, err := base64.StdEncoding.DecodeString(peerPubB64)
	if err != nil {
		return nil, fmt.Errorf("decode peer public key: %w", err)
	}
	peerPub, err := ecdh.X25519().NewPublicKey(rawPeer)
	if err != nil {
		return nil, fmt.Errorf("parse x25519 public key: %w", err)
	}
	secret, err := id.PrivateKey.ECDH(peerPub)
	if err != nil {
		return nil, fmt.Errorf("ecdh exchange: %w", err)
	}
	h := sha256.New()
	h.Write([]byte("meshmind-e2ee-v1:"))
	h.Write(secret)
	return h.Sum(nil), nil
}

// EncryptForPeer encrypts plaintext for the specified X25519 peer using AES-256-GCM.
func (id *Identity) EncryptForPeer(peerPubB64 string, plaintext []byte) (string, error) {
	key, err := id.DeriveSharedKey(peerPubB64)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plaintext, nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptFromPeer decrypts an AES-256-GCM payload received from the specified X25519 peer.
func (id *Identity) DecryptFromPeer(peerPubB64, payloadB64 string) ([]byte, error) {
	key, err := id.DeriveSharedKey(peerPubB64)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(payloadB64)
	if err != nil {
		return nil, fmt.Errorf("decode payload: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize() {
		return nil, errors.New("ciphertext too short")
	}
	nonce, ciphertext := raw[:gcm.NonceSize()], raw[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ciphertext, nil)
}
