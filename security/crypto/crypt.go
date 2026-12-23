// Package crypt provides Go-first stdlib symmetric AEAD encryption (AES-256-GCM)
// with key rotation and HMAC-SHA256 payload signing.
package crypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	// KeySize is the required 32-byte key length for AES-256-GCM.
	KeySize = 32
	version = "v1"
)

var (
	// ErrInvalidKey is returned when an encryption or signing key is malformed or too short.
	ErrInvalidKey = errors.New("crypt: invalid key")
	// ErrInvalidCiphertext is returned when ciphertext is malformed or fails authentication.
	ErrInvalidCiphertext = errors.New("crypt: invalid or corrupted ciphertext")
	// ErrInvalidSignature is returned when an HMAC signature fails verification.
	ErrInvalidSignature = errors.New("crypt: invalid signature")
	// ErrExpired is returned when a time-bounded signed payload has expired.
	ErrExpired = errors.New("crypt: payload expired")
)

// GenerateKey returns a cryptographically random 32-byte key.
func GenerateKey() ([]byte, error) {
	key := make([]byte, KeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("crypt: generate key: %w", err)
	}
	return key, nil
}

// ParseKey decodes a base64-encoded 32-byte key (supporting "base64:" prefix).
func ParseKey(encoded string) ([]byte, error) {
	raw := strings.TrimPrefix(strings.TrimSpace(encoded), "base64:")
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidKey, err)
	}
	if len(key) != KeySize {
		return nil, fmt.Errorf("%w: expected %d bytes, got %d", ErrInvalidKey, KeySize, len(key))
	}
	return key, nil
}

// Encrypter encrypts and decrypts payloads using AES-256-GCM with optional key rotation.
type Encrypter struct {
	primary   cipher.AEAD
	fallbacks []cipher.AEAD
}

// NewEncrypter constructs an Encrypter using primaryKey (32 bytes) for encryption and
// decryption, plus optional previousKeys tried in order during decryption for key rotation.
func NewEncrypter(primaryKey []byte, previousKeys ...[]byte) (*Encrypter, error) {
	primary, err := newGCM(primaryKey)
	if err != nil {
		return nil, err
	}
	fallbacks := make([]cipher.AEAD, 0, len(previousKeys))
	for _, k := range previousKeys {
		aead, err := newGCM(k)
		if err != nil {
			return nil, err
		}
		fallbacks = append(fallbacks, aead)
	}
	return &Encrypter{
		primary:   primary,
		fallbacks: fallbacks,
	}, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("%w: expected %d bytes, got %d", ErrInvalidKey, KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidKey, err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypt: new gcm: %w", err)
	}
	return aead, nil
}

// Encrypt encrypts plaintext into a self-contained, URL-safe base64 token.
func (e *Encrypter) Encrypt(plaintext []byte) (string, error) {
	nonce := make([]byte, e.primary.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("crypt: generate nonce: %w", err)
	}
	sealed := e.primary.Seal(nil, nonce, plaintext, []byte(version))
	combined := make([]byte, len(nonce)+len(sealed))
	copy(combined, nonce)
	copy(combined[len(nonce):], sealed)
	return version + "." + base64.RawURLEncoding.EncodeToString(combined), nil
}

// Decrypt authenticates and decrypts a token produced by Encrypt.
func (e *Encrypter) Decrypt(token string) ([]byte, error) {
	ver, payload, ok := strings.Cut(token, ".")
	if !ok || ver != version || payload == "" {
		return nil, ErrInvalidCiphertext
	}
	combined, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, ErrInvalidCiphertext
	}

	if pt, ok := openWith(e.primary, combined); ok {
		return pt, nil
	}
	for _, fb := range e.fallbacks {
		if pt, ok := openWith(fb, combined); ok {
			return pt, nil
		}
	}
	return nil, ErrInvalidCiphertext
}

func openWith(aead cipher.AEAD, combined []byte) ([]byte, bool) {
	ns := aead.NonceSize()
	if len(combined) < ns+aead.Overhead() {
		return nil, false
	}
	pt, err := aead.Open(nil, combined[:ns], combined[ns:], []byte(version))
	if err != nil {
		return nil, false
	}
	return pt, true
}

// EncryptString encrypts a UTF-8 string.
func (e *Encrypter) EncryptString(plaintext string) (string, error) {
	return e.Encrypt([]byte(plaintext))
}

// DecryptString decrypts a token into a UTF-8 string.
func (e *Encrypter) DecryptString(token string) (string, error) {
	b, err := e.Decrypt(token)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// EncryptJSON marshals v as JSON and encrypts it.
func EncryptJSON[T any](e *Encrypter, v T) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("crypt: marshal json: %w", err)
	}
	return e.Encrypt(b)
}

// DecryptJSON decrypts token and unmarshals the JSON into T.
func DecryptJSON[T any](e *Encrypter, token string) (T, error) {
	var zero T
	b, err := e.Decrypt(token)
	if err != nil {
		return zero, err
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return zero, fmt.Errorf("crypt: unmarshal json: %w", err)
	}
	return out, nil
}

// Signer creates and verifies HMAC-SHA256 signed payloads with optional key rotation.
type Signer struct {
	primary   []byte
	fallbacks [][]byte
	now       func() time.Time
}

// NewSigner constructs a Signer with a primary secret (>= 16 bytes) and optional previous secrets.
func NewSigner(primarySecret []byte, previousSecrets ...[]byte) (*Signer, error) {
	if len(primarySecret) < 16 {
		return nil, fmt.Errorf("%w: signer secret must be at least 16 bytes", ErrInvalidKey)
	}
	for _, s := range previousSecrets {
		if len(s) < 16 {
			return nil, fmt.Errorf("%w: fallback signer secret must be at least 16 bytes", ErrInvalidKey)
		}
	}
	pCopy := append([]byte(nil), primarySecret...)
	fbCopy := make([][]byte, len(previousSecrets))
	for i, s := range previousSecrets {
		fbCopy[i] = append([]byte(nil), s...)
	}
	return &Signer{
		primary:   pCopy,
		fallbacks: fbCopy,
		now:       time.Now,
	}, nil
}

// Sign encodes payload with an HMAC-SHA256 signature.
func (s *Signer) Sign(payload []byte) string {
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := computeMAC(s.primary, encoded)
	return encoded + "." + base64.RawURLEncoding.EncodeToString(mac)
}

// Verify checks the HMAC-SHA256 signature and returns the original payload.
func (s *Signer) Verify(token string) ([]byte, error) {
	encoded, sigB64, ok := strings.Cut(token, ".")
	if !ok || encoded == "" || sigB64 == "" {
		return nil, ErrInvalidSignature
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return nil, ErrInvalidSignature
	}

	valid := hmac.Equal(sig, computeMAC(s.primary, encoded))
	if !valid {
		for _, fb := range s.fallbacks {
			if hmac.Equal(sig, computeMAC(fb, encoded)) {
				valid = true
				break
			}
		}
	}
	if !valid {
		return nil, ErrInvalidSignature
	}

	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, ErrInvalidSignature
	}
	return payload, nil
}

// SignWithTTL signs payload together with an expiration timestamp.
func (s *Signer) SignWithTTL(payload []byte, ttl time.Duration) string {
	exp := s.now().Add(ttl).UnixNano()
	envelope := strconv.FormatInt(exp, 10) + ":" + base64.RawURLEncoding.EncodeToString(payload)
	return s.Sign([]byte(envelope))
}

// VerifyWithTTL verifies the signature and checks that the payload has not expired.
func (s *Signer) VerifyWithTTL(token string) ([]byte, error) {
	envelope, err := s.Verify(token)
	if err != nil {
		return nil, err
	}
	expStr, dataB64, ok := strings.Cut(string(envelope), ":")
	if !ok {
		return nil, ErrInvalidSignature
	}
	expUnix, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return nil, ErrInvalidSignature
	}
	if s.now().UnixNano() > expUnix {
		return nil, ErrExpired
	}
	payload, err := base64.RawURLEncoding.DecodeString(dataB64)
	if err != nil {
		return nil, ErrInvalidSignature
	}
	return payload, nil
}

func computeMAC(secret []byte, data string) []byte {
	m := hmac.New(sha256.New, secret)
	_, _ = m.Write([]byte(data))
	return m.Sum(nil)
}
