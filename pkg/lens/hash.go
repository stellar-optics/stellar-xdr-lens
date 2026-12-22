package lens

import (
	"crypto/sha256"
	"fmt"

	"github.com/stellar/go-stellar-sdk/network"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// TransactionHash returns the hash that is signed for a V0, V1 or fee-bump
// envelope on the network identified by passphrase. For a fee bump this is the
// outer hash; see InnerTransactionHash.
func TransactionHash(env *xdr.TransactionEnvelope, passphrase string) ([32]byte, error) {
	if env == nil || passphrase == "" {
		return [32]byte{}, fmt.Errorf("%w: transaction hash needs an envelope and a network passphrase", ErrInvalidArgument)
	}
	return network.HashTransactionInEnvelope(*env, passphrase)
}

// InnerTransactionHash returns the hash of the transaction wrapped by a
// fee-bump envelope.
func InnerTransactionHash(env *xdr.TransactionEnvelope, passphrase string) ([32]byte, error) {
	if env == nil || env.FeeBump == nil || env.FeeBump.Tx.InnerTx.V1 == nil {
		return [32]byte{}, fmt.Errorf("%w: not a fee-bump envelope", ErrInvalidArgument)
	}
	return TransactionHash(&xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1:   env.FeeBump.Tx.InnerTx.V1,
	}, passphrase)
}

// LedgerHeaderHash returns the SHA-256 of the XDR-encoded ledger header. For a
// LedgerHeaderHistoryEntry, pass its Header field.
func LedgerHeaderHash(header *xdr.LedgerHeader) ([32]byte, error) {
	if header == nil {
		return [32]byte{}, fmt.Errorf("%w: nil ledger header", ErrInvalidArgument)
	}
	raw, err := header.MarshalBinary()
	if err != nil {
		return [32]byte{}, fmt.Errorf("encoding ledger header: %w", err)
	}
	return sha256.Sum256(raw), nil
}
