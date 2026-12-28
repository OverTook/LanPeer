package main

import (
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/scrypt"
)

type keys struct {
	sign []byte
	aead cipher.AEAD
}

func deriveMaster(secret string) ([]byte, error) {
	return scrypt.Key([]byte(secret), []byte("lanpeer/v1/app-salt"), 1<<15, 8, 1, 32)
}

func newKeys(master []byte) (*keys, error) {
	sign, err := hkdf.Expand(sha256.New, master, "lanpeer/v1/announce-hmac", 32)
	if err != nil {
		return nil, err
	}
	enc, err := hkdf.Expand(sha256.New, master, "lanpeer/v1/message-aead", 32)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(enc)
	return &keys{sign, aead}, err
}

// seal returns nonce||ciphertext.
func (k *keys) seal(plain []byte, aad string) []byte {
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	rand.Read(nonce)
	return k.aead.Seal(nonce, nonce, plain, []byte(aad))
}

func (k *keys) open(box []byte, aad string) (plain []byte, nonce string, err error) {
	if len(box) < chacha20poly1305.NonceSizeX {
		return nil, "", errors.New("short frame")
	}
	n := box[:chacha20poly1305.NonceSizeX]
	plain, err = k.aead.Open(nil, n, box[len(n):], []byte(aad))
	return plain, string(n), err
}

// announce is broadcast signed but not encrypted, so what the sessions are about travels sealed.
type announce struct {
	V         int           `json:"v"`
	MachineID string        `json:"machine_id"`
	Name      string        `json:"name"`
	Sessions  []annoSession `json:"sessions"`
	Port      int           `json:"port"`
	TS        int64         `json:"ts"`
	Nonce     string        `json:"nonce"`
	HMAC      string        `json:"hmac"`
}

type annoSession struct {
	ID   string `json:"id"`
	Info []byte `json:"info"` // sealed sessionInfo
}

func (k *keys) mac(a announce) string {
	a.HMAC = ""
	b, _ := json.Marshal(a)
	m := hmac.New(sha256.New, k.sign)
	m.Write(b)
	return hex.EncodeToString(m.Sum(nil))
}

func (k *keys) verify(a announce) bool {
	return a.V == protocol && hmac.Equal([]byte(a.HMAC), []byte(k.mac(a)))
}
