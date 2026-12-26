package lens

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"golang.org/x/crypto/blake2b"
)

// FingerprintAlgorithm names the hash function used by Fingerprint.
type FingerprintAlgorithm string

const (
	// FingerprintSHA256 is SHA-256.
	FingerprintSHA256 FingerprintAlgorithm = "sha256"
	// FingerprintBLAKE2b is BLAKE2b with a 256-bit digest and no key.
	FingerprintBLAKE2b FingerprintAlgorithm = "blake2b"
)

// FingerprintAlgorithms lists the supported algorithms, default first.
func FingerprintAlgorithms() []FingerprintAlgorithm {
	return []FingerprintAlgorithm{FingerprintSHA256, FingerprintBLAKE2b}
}

// ValueFingerprint identifies an XDR value by its type and content.
type ValueFingerprint struct {
	// Type is the registered XDR type name.
	Type string `json:"type"`
	// Algorithm is the hash function that produced Digest.
	Algorithm FingerprintAlgorithm `json:"algorithm"`
	// Digest is the lowercase hex digest of the canonical XDR bytes.
	Digest string `json:"digest"`
}

// String returns the fingerprint as "Type:algorithm:digest".
func (f ValueFingerprint) String() string {
	return f.Type + ":" + string(f.Algorithm) + ":" + f.Digest
}

// Fingerprint hashes the canonical XDR encoding of v.
//
// The digest covers the XDR bytes alone, so it can be reproduced with any hash
// tool. Distinct types can share an encoding, so compare whole fingerprints
// rather than digests: the type name is what keeps those values apart.
//
// A fingerprint is not a transaction hash, which also covers the network id
// and leaves out the signatures. Use TransactionHash for that.
func Fingerprint(v *Value, algorithm FingerprintAlgorithm) (ValueFingerprint, error) {
	if v == nil || v.Raw == nil {
		return ValueFingerprint{}, fmt.Errorf("%w: cannot fingerprint a nil value", ErrInvalidArgument)
	}
	var sum func([]byte) [32]byte
	switch algorithm {
	case FingerprintSHA256:
		sum = sha256.Sum256
	case FingerprintBLAKE2b:
		sum = blake2b.Sum256
	default:
		return ValueFingerprint{}, fmt.Errorf("%w: unknown fingerprint algorithm %q (want sha256 or blake2b)", ErrInvalidArgument, algorithm)
	}
	canonical, err := CanonicalEncode(v.Raw)
	if err != nil {
		return ValueFingerprint{}, fmt.Errorf("fingerprinting %s: %w", v.Type, err)
	}
	digest := sum(canonical)
	return ValueFingerprint{Type: v.Type, Algorithm: algorithm, Digest: hex.EncodeToString(digest[:])}, nil
}
