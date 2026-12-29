// Package update finds, checks and downloads new versions of the app.
//
// Every release carries update.json, which lists its downloads with their
// sizes and SHA-256 sums, and update.json.sig, an Ed25519 signature of that
// file. The app only trusts a release whose signature matches the public key
// built into it, so nobody can hand people a fake update, not even someone
// who gets into the place the downloads are kept.
package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"golang.org/x/crypto/argon2"
)

const (
	// ManifestName and SignatureName are the two files each release adds.
	ManifestName  = "update.json"
	SignatureName = "update.json.sig"

	// signedPrefix keeps a signature for an update from ever being valid
	// for anything else signed with the same key.
	signedPrefix = "app update v1\n"

	// MinSecretLen is the shortest signing secret the release tool accepts.
	MinSecretLen = 32

	maxDownload = 200 << 20
)

// Manifest is update.json.
type Manifest struct {
	Version string `json:"version"`
	Files   []File `json:"files"`
}

// File is one download of a release.
type File struct {
	OS   string `json:"os"`
	Arch string `json:"arch"`
	Name string `json:"name"`
	// Program is where the program is inside a .zip or .tar.gz. It is
	// empty when the download is the program itself.
	Program string `json:"program,omitempty"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

// For returns the download for an operating system and processor.
func (m Manifest) For(goos, goarch string) (File, bool) {
	for _, f := range m.Files {
		if f.OS == goos && f.Arch == goarch {
			return f, true
		}
	}
	return File{}, false
}

// SigningKey turns the release secret into the signing key. Working it out
// from a secret means the owner only keeps one long password: there is no key file
// to make, store or lose. Argon2id makes guessing slow, since the public key
// is in every copy of the app.
func SigningKey(secret string) (ed25519.PrivateKey, error) {
	if len(secret) < MinSecretLen {
		return nil, fmt.Errorf("the update signing secret must be at least %d characters", MinSecretLen)
	}
	// Never change these: a different key means every installed copy
	// refuses the next update.
	seed := argon2.IDKey([]byte(secret), []byte("app update signing key v1"), 3, 64<<10, 1, ed25519.SeedSize)
	return ed25519.NewKeyFromSeed(seed), nil
}

// PublicKey is the form of the key that is built into the app.
func PublicKey(key ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))
}

// Sign returns the contents of update.json.sig.
func Sign(key ed25519.PrivateKey, manifest []byte) []byte {
	sig := ed25519.Sign(key, append([]byte(signedPrefix), manifest...))
	return []byte(base64.StdEncoding.EncodeToString(sig) + "\n")
}

var errSignature = errors.New("the update's signature does not match")

// Open checks the signature of an update.json and reads it.
func Open(publicKey string, manifest, signature []byte) (Manifest, error) {
	pub, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return Manifest{}, errors.New("this copy has no valid update key")
	}
	sig, err := base64.StdEncoding.DecodeString(string(trimNewline(signature)))
	if err != nil || !ed25519.Verify(pub, append([]byte(signedPrefix), manifest...), sig) {
		return Manifest{}, errSignature
	}
	var m Manifest
	if err := json.Unmarshal(manifest, &m); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", ManifestName, err)
	}
	if _, ok := ParseVersion(m.Version); !ok {
		return Manifest{}, fmt.Errorf("%s: %q is not a release version", ManifestName, m.Version)
	}
	for _, f := range m.Files {
		sum, err := hex.DecodeString(f.SHA256)
		if err != nil || len(sum) != 32 || f.Size <= 0 || f.Size > maxDownload || f.Name == "" || filepath.Base(f.Name) != f.Name {
			return Manifest{}, fmt.Errorf("%s: bad entry for %s/%s", ManifestName, f.OS, f.Arch)
		}
	}
	return m, nil
}

func trimNewline(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}
