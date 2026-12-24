package lens

import (
	"fmt"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// DefaultBaseReserve is 0.5 XLM in stroops (5_000_000).
const DefaultBaseReserve = int64(5_000_000)

// LowStartingBalanceRule warns on CreateAccount operations with a starting balance below 2 * DefaultBaseReserve.
func LintLowStartingBalance(tx *xdr.TransactionEnvelope, baseReserve int64) []LintDiagnostic {
	if baseReserve <= 0 {
		baseReserve = DefaultBaseReserve
	}
	minBalance := 2 * baseReserve
	var diags []LintDiagnostic
	ops := txOperations(tx)
	for i, op := range ops {
		if op.Body.Type == xdr.OperationTypeCreateAccount {
			ca := op.Body.CreateAccountOp
			if int64(ca.StartingBalance) < minBalance {
				gotXLM := float64(ca.StartingBalance) / 10_000_000
				minXLM := float64(minBalance) / 10_000_000
				diags = append(diags, LintDiagnostic{
					Rule:     "low-starting-balance",
					Severity: "WARN",
					OpIndex:  i,
					Message:  fmt.Sprintf("starting balance of %.1f XLM is below the minimum useful balance of %.1f XLM (2 base reserves)", gotXLM, minXLM),
					Hint:     "The new account needs at least 1 XLM to hold its own entry; fund with more to allow trustlines and offers",
				})
			}
		}
	}
	return diags
}

// ExcessiveOperationsRule warns on transactions exceeding N operations.
func LintExcessiveOperations(tx *xdr.TransactionEnvelope, threshold int) []LintDiagnostic {
	if threshold <= 0 {
		threshold = 20
	}
	ops := txOperations(tx)
	if len(ops) > threshold {
		return []LintDiagnostic{{
			Rule:     "excessive-operations",
			Severity: "WARN",
			Message:  fmt.Sprintf("transaction contains %d operations; this is unusually high and may indicate a generation error", len(ops)),
			Hint:     "Consider splitting into multiple transactions for better failure isolation",
		}}
	}
	return nil
}

func txOperations(tx *xdr.TransactionEnvelope) []xdr.Operation {
	switch tx.Type {
	case xdr.EnvelopeTypeEnvelopeTypeTxV0:
		if tx.V0 != nil {
			return tx.V0.Tx.Operations
		}
	case xdr.EnvelopeTypeEnvelopeTypeTx:
		if tx.V1 != nil {
			return tx.V1.Tx.Operations
		}
	case xdr.EnvelopeTypeEnvelopeTypeFeeBump:
		if tx.FeeBump != nil && tx.FeeBump.Tx.InnerTx.V1 != nil {
			return tx.FeeBump.Tx.InnerTx.V1.Tx.Operations
		}
	}
	return nil
}

type LintDiagnostic struct {
	Rule     string
	Severity string
	OpIndex  *int
	Message  string
	Hint     string
}
