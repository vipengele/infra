// Package secretstore implements the git-native encrypted secret store of
// ADR-0017: app secret values live age-encrypted in the consumer repo at
// resources/<env>/secrets.enc.yaml, keyed by (service, KEY), encrypted to a
// committed X25519 recipient recorded in the store file itself. Only the holder of
// the matching master identity can decrypt them.
//
// Identities and recipients are native X25519 age keys; no other key type is
// accepted.
package secretstore

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"filippo.io/age"
	"filippo.io/age/armor"
)

// IdentityEnvVar is the environment variable the age master identity is read
// from. Its value is an AGE-SECRET-KEY-… string.
const IdentityEnvVar = "VPG_INFRA_SECRETS_KEY"

// GenerateIdentity mints a fresh X25519 age key pair, returning the private
// identity (AGE-SECRET-KEY-…) and its public recipient (age1…).
func GenerateIdentity() (identity, recipient string, err error) {
	id, err := age.GenerateX25519Identity() //nolint:staticcheck // SA1019: the store's key format is X25519, not a hybrid key
	if err != nil {
		return "", "", fmt.Errorf("generate age identity: %w", err)
	}
	return id.String(), id.Recipient().String(), nil
}

// ParseRecipient checks that s is a valid X25519 age recipient (age1…).
func ParseRecipient(s string) error {
	if _, err := age.ParseX25519Recipient(strings.TrimSpace(s)); err != nil { //nolint:staticcheck // SA1019: X25519 recipients, see GenerateIdentity
		return fmt.Errorf("parse age recipient: %w", err)
	}
	return nil
}

// Encrypt age-encrypts plaintext to an X25519 recipient (age1…) and returns
// the ASCII-armored ciphertext — armored so it diffs and reviews as text in
// the committed store. The recipient is trimmed first: it typically arrives
// from a file or flag value carrying a trailing newline.
func Encrypt(plaintext []byte, recipient string) (string, error) {
	r, err := age.ParseX25519Recipient(strings.TrimSpace(recipient)) //nolint:staticcheck // SA1019: X25519 recipients, see GenerateIdentity
	if err != nil {
		return "", fmt.Errorf("parse age recipient: %w", err)
	}
	var out bytes.Buffer
	aw := armor.NewWriter(&out)
	w, err := age.Encrypt(aw, r)
	if err != nil {
		return "", fmt.Errorf("init age encryption: %w", err)
	}
	if _, err := w.Write(plaintext); err != nil {
		return "", fmt.Errorf("write age plaintext: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", fmt.Errorf("finalize age ciphertext: %w", err)
	}
	if err := aw.Close(); err != nil {
		return "", fmt.Errorf("finalize armor: %w", err)
	}
	return out.String(), nil
}

// Decrypt decrypts an ASCII-armored ciphertext with an X25519 identity
// (AGE-SECRET-KEY-…). The plaintext is returned in memory and never written
// to disk.
func Decrypt(armored, identity string) ([]byte, error) {
	id, err := age.ParseX25519Identity(strings.TrimSpace(identity))
	if err != nil {
		return nil, fmt.Errorf("parse age identity: %w", err)
	}
	r, err := age.Decrypt(armor.NewReader(strings.NewReader(strings.TrimSpace(armored))), id)
	if err != nil {
		return nil, fmt.Errorf("decrypt secret: %w", err)
	}
	plaintext, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read decrypted secret: %w", err)
	}
	return plaintext, nil
}

// CheckCiphertext checks, without the key, that s is an armored age file: armor
// alone is any base64, which includes an encoded plaintext. A wrong header MAC or
// a damaged payload passes, as only the key's holder can detect either. The error
// may quote s.
func CheckCiphertext(s string) error {
	// An identity that opens nothing makes age parse the whole header and then
	// report that no stanza matches it.
	id, err := age.GenerateX25519Identity() //nolint:staticcheck // SA1019: X25519 recipients, see GenerateIdentity
	if err != nil {
		return fmt.Errorf("generate age identity: %w", err)
	}
	r := armor.NewReader(strings.NewReader(s))
	_, err = age.Decrypt(r, id)
	var noMatch *age.NoIdentityMatchError
	if !errors.As(err, &noMatch) {
		return fmt.Errorf("parse age file: %w", err)
	}
	// Decrypt stops after the header, and damaged armor shows only when read.
	if _, err := io.Copy(io.Discard, r); err != nil {
		return fmt.Errorf("read armor: %w", err)
	}
	return nil
}

// IdentityFromEnv reads the age master identity from IdentityEnvVar, with an
// actionable error when it is unset.
func IdentityFromEnv() (string, error) {
	id := strings.TrimSpace(os.Getenv(IdentityEnvVar))
	if id == "" {
		return "", fmt.Errorf("%s is unset — set it to the age master identity (AGE-SECRET-KEY-…)", IdentityEnvVar)
	}
	return id, nil
}
