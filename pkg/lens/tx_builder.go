package lens

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// ErrInvalidTxSpec is returned when a transaction template is missing required fields or malformed.
var ErrInvalidTxSpec = errors.New("invalid transaction specification")

// TxSpec defines a simplified JSON specification for constructing an xdr.TransactionEnvelope.
type txSpec struct {
	Type            string            `json:"type,omitempty"` // "v1" (default), "v0", "fee_bump"
	SourceAccount   string            `json:"source_account"`
	Fee             any               `json:"fee"`
	Sequence        any               `json:"sequence"`
	TimeBounds      *timeBoundsSpec   `json:"time_bounds,omitempty"`
	LedgerBounds    *ledgerBoundsSpec `json:"ledger_bounds,omitempty"`
	MinSeqNum       any               `json:"min_seq_num,omitempty"`
	MinSeqAge       any               `json:"min_seq_age,omitempty"`
	MinSeqLedgerGap any               `json:"min_seq_ledger_gap,omitempty"`
	ExtraSigners    []string          `json:"extra_signers,omitempty"`
	Memo            any               `json:"memo,omitempty"`
	Operations      []operationSpec   `json:"operations"`
	Signatures      []signatureSpec   `json:"signatures,omitempty"`
	SorobanData     *sorobanDataSpec  `json:"soroban_data,omitempty"`
	FeeBump         *feeBumpSpec      `json:"fee_bump,omitempty"`
}

// TimeBoundsSpec defines transaction valid time ranges.
type timeBoundsSpec struct {
	Min any `json:"min"`
	Max any `json:"max"`
}

// LedgerBoundsSpec defines transaction valid ledger ranges.
type ledgerBoundsSpec struct {
	Min any `json:"min"`
	Max any `json:"max"`
}

// SignatureSpec defines an existing cryptographic signature with optional hint.
type signatureSpec struct {
	Hint      string `json:"hint,omitempty"`
	Signature string `json:"signature"`
}

// FeeBumpSpec defines parameters for fee-bump transactions.
type feeBumpSpec struct {
	FeeSource string  `json:"fee_source"`
	MaxFee    any     `json:"max_fee"`
	InnerTx   *txSpec `json:"inner_tx,omitempty"`
}

// SorobanDataSpec defines Soroban footprint and resource fee data.
type sorobanDataSpec struct {
	ResourceFee     any      `json:"resource_fee"`
	DiskReadBytes   any      `json:"disk_read_bytes,omitempty"`
	WriteBytes      any      `json:"write_bytes,omitempty"`
	Instructions    any      `json:"instructions,omitempty"`
	ReadOnly        []string `json:"read_only,omitempty"`
	ReadWrite       []string `json:"read_write,omitempty"`
	ArchivedEntries []uint32 `json:"archived_entries,omitempty"`
}

// UnmarshalJSON accepts footprint keys as base64 XDR strings or as the
// structured JSON form that encode supports for LedgerKey. Structured entries
// are normalised to base64 so SorobanDataSpec keeps a simple []string shape.
func (s *sorobanDataSpec) UnmarshalJSON(data []byte) error {
	var raw struct {
		ResourceFee     any               `json:"resource_fee"`
		DiskReadBytes   any               `json:"disk_read_bytes"`
		WriteBytes      any               `json:"write_bytes"`
		Instructions    any               `json:"instructions"`
		ReadOnly        []json.RawMessage `json:"read_only"`
		ReadWrite       []json.RawMessage `json:"read_write"`
		ArchivedEntries []uint32          `json:"archived_entries"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	readOnly, err := decodeFootprintSpec(raw.ReadOnly, "read_only")
	if err != nil {
		return err
	}
	readWrite, err := decodeFootprintSpec(raw.ReadWrite, "read_write")
	if err != nil {
		return err
	}
	*s = sorobanDataSpec{
		ResourceFee:     raw.ResourceFee,
		DiskReadBytes:   raw.DiskReadBytes,
		WriteBytes:      raw.WriteBytes,
		Instructions:    raw.Instructions,
		ReadOnly:        readOnly,
		ReadWrite:       readWrite,
		ArchivedEntries: raw.ArchivedEntries,
	}
	return nil
}

// decodeFootprintSpec normalises one footprint list. String entries are kept
// verbatim (base64 XDR); object entries are encoded through the LedgerKey
// structural encoder.
func decodeFootprintSpec(items []json.RawMessage, field string) ([]string, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(items))
	for i, raw := range items {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return nil, fmt.Errorf("%w: soroban_data %s[%d]: empty ledger key", ErrInvalidTxSpec, field, i)
		}
		if trimmed[0] == '"' {
			var str string
			if err := json.Unmarshal(trimmed, &str); err != nil {
				return nil, fmt.Errorf("%w: soroban_data %s[%d]: %w", ErrInvalidTxSpec, field, i, err)
			}
			out = append(out, str)
			continue
		}
		var value any
		if err := decodeJSONNumberValue(trimmed, &value); err != nil {
			return nil, fmt.Errorf("%w: soroban_data %s[%d]: %w", ErrInvalidTxSpec, field, i, err)
		}
		encoded, err := EncodeJSONValue("LedgerKey", value)
		if err != nil {
			return nil, fmt.Errorf("%w: soroban_data %s[%d]: %w", ErrInvalidTxSpec, field, i, err)
		}
		out = append(out, encoded)
	}
	return out, nil
}

// decodeJSONNumberValue decodes JSON into dst with json.Number preserved for
// any-typed fields, so large integers do not lose precision through float64.
func decodeJSONNumberValue(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(dst)
}

// operationSpec defines an individual transaction operation.
type operationSpec struct {
	Type               string `json:"type"`
	SourceAccount      string `json:"source_account,omitempty"`
	Destination        string `json:"destination,omitempty"`
	StartingBalance    any    `json:"starting_balance,omitempty"`
	Asset              any    `json:"asset,omitempty"`
	Line               any    `json:"line,omitempty"`
	Amount             any    `json:"amount,omitempty"`
	Price              any    `json:"price,omitempty"`
	OfferID            any    `json:"offer_id,omitempty"`
	Selling            any    `json:"selling,omitempty"`
	Buying             any    `json:"buying,omitempty"`
	BuyAmount          any    `json:"buy_amount,omitempty"`
	SendAsset          any    `json:"send_asset,omitempty"`
	SendMax            any    `json:"send_max,omitempty"`
	SendAmount         any    `json:"send_amount,omitempty"`
	DestAsset          any    `json:"dest_asset,omitempty"`
	DestMin            any    `json:"dest_min,omitempty"`
	DestAmount         any    `json:"dest_amount,omitempty"`
	Path               []any  `json:"path,omitempty"`
	Name               string `json:"name,omitempty"`
	Value              any    `json:"value,omitempty"`
	DataName           string `json:"data_name,omitempty"`
	DataValue          any    `json:"data_value,omitempty"`
	BumpTo             any    `json:"bump_to,omitempty"`
	InflationDest      string `json:"inflation_dest,omitempty"`
	SetFlags           any    `json:"set_flags,omitempty"`
	ClearFlags         any    `json:"clear_flags,omitempty"`
	MasterWeight       any    `json:"master_weight,omitempty"`
	LowThreshold       any    `json:"low_threshold,omitempty"`
	MedThreshold       any    `json:"med_threshold,omitempty"`
	HighThreshold      any    `json:"high_threshold,omitempty"`
	HomeDomain         string `json:"home_domain,omitempty"`
	Signer             any    `json:"signer,omitempty"`
	Function           string `json:"function,omitempty"`
	ContractID         string `json:"contract_id,omitempty"`
	Contract           string `json:"contract,omitempty"`
	FunctionName       string `json:"function_name,omitempty"`
	Args               []any  `json:"args,omitempty"`
	Wasm               any    `json:"wasm,omitempty"`
	ContractIdPreimage any    `json:"contract_id_preimage,omitempty"`
	Executable         any    `json:"executable,omitempty"`
	ConstructorArgs    []any  `json:"constructor_args,omitempty"`
	Address            string `json:"address,omitempty"`
	Salt               any    `json:"salt,omitempty"`
	WasmHash           any    `json:"wasm_hash,omitempty"`
	Limit              any    `json:"limit,omitempty"`
	Authorize          any    `json:"authorize,omitempty"`
	Trustor            string `json:"trustor,omitempty"`
	Auth               []any  `json:"auth,omitempty"`
	LedgerKey          any    `json:"ledger_key,omitempty"`
	ExtendTo           any    `json:"extend_to,omitempty"`
	Claimants          any    `json:"claimants,omitempty"`
	PoolID             string `json:"pool_id,omitempty"`
	MaxAmountA         any    `json:"max_amount_a,omitempty"`
	MaxAmountB         any    `json:"max_amount_b,omitempty"`
	MinPrice           any    `json:"min_price,omitempty"`
	MaxPrice           any    `json:"max_price,omitempty"`
	Shares             any    `json:"shares,omitempty"`
	MinAmountA         any    `json:"min_amount_a,omitempty"`
	MinAmountB         any    `json:"min_amount_b,omitempty"`
	BalanceID          string `json:"balance_id,omitempty"`
	SponsoredID        string `json:"sponsored_id,omitempty"`
	From               string `json:"from,omitempty"`
	AssetCode          string `json:"asset_code,omitempty"`
}

// BuildTransactionEnvelopeFromJSON parses JSON bytes and constructs a TransactionEnvelope.
func BuildTransactionEnvelopeFromJSON(data []byte) (xdr.TransactionEnvelope, error) {
	if len(data) == 0 {
		return xdr.TransactionEnvelope{}, fmt.Errorf("%w: empty JSON payload", ErrInvalidTxSpec)
	}

	var rawMap map[string]any
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if err := dec.Decode(&rawMap); err != nil {
		return xdr.TransactionEnvelope{}, fmt.Errorf("%w: invalid JSON syntax: %w", ErrInvalidTxSpec, err)
	}

	spec, err := unmarshalTxSpecFromMap(rawMap)
	if err != nil {
		return xdr.TransactionEnvelope{}, err
	}
	return buildTransactionEnvelope(spec)
}

// BuildTransactionEnvelopeFromJSONStrict validates JSON against the strict schema before building.
func BuildTransactionEnvelopeFromJSONStrict(data []byte) (xdr.TransactionEnvelope, error) {
	if err := ValidateJSON(data, StrictTxSpecSchema()); err != nil {
		return xdr.TransactionEnvelope{}, err
	}
	return BuildTransactionEnvelopeFromJSON(data)
}

// EncodeTransactionEnvelopeBase64 builds the transaction envelope and serialises it to base64 XDR.
func encodeTransactionEnvelopeBase64(spec *txSpec) (string, error) {
	env, err := buildTransactionEnvelope(spec)
	if err != nil {
		return "", err
	}
	bytes, err := env.MarshalBinary()
	if err != nil {
		return "", fmt.Errorf("envelope encode binary: %w", err)
	}
	return base64.StdEncoding.EncodeToString(bytes), nil
}

// BuildTransactionEnvelope creates an xdr.TransactionEnvelope from a TxSpec.
func buildTransactionEnvelope(spec *txSpec) (xdr.TransactionEnvelope, error) {
	var env xdr.TransactionEnvelope
	if spec == nil {
		return env, fmt.Errorf("%w: nil TxSpec", ErrInvalidTxSpec)
	}

	typ := strings.ToLower(strings.TrimSpace(spec.Type))
	if typ == "fee_bump" || (typ == "" && spec.FeeBump != nil) {
		feeBumpTx, err := buildFeeBumpTransaction(spec)
		if err != nil {
			return env, err
		}
		sigs, err := buildSignatures(spec.Signatures)
		if err != nil {
			return env, err
		}
		return xdr.TransactionEnvelope{
			Type: xdr.EnvelopeTypeEnvelopeTypeTxFeeBump,
			FeeBump: &xdr.FeeBumpTransactionEnvelope{
				Tx:         feeBumpTx,
				Signatures: sigs,
			},
		}, nil
	}

	if typ == "v0" {
		txV0, err := buildTransactionV0(spec)
		if err != nil {
			return env, err
		}
		sigs, err := buildSignatures(spec.Signatures)
		if err != nil {
			return env, err
		}
		return xdr.TransactionEnvelope{
			Type: xdr.EnvelopeTypeEnvelopeTypeTxV0,
			V0: &xdr.TransactionV0Envelope{
				Tx:         txV0,
				Signatures: sigs,
			},
		}, nil
	}

	// Default to V1 envelope
	txV1, err := buildTransaction(spec)
	if err != nil {
		return env, err
	}
	sigs, err := buildSignatures(spec.Signatures)
	if err != nil {
		return env, err
	}
	return xdr.TransactionEnvelope{
		Type: xdr.EnvelopeTypeEnvelopeTypeTx,
		V1: &xdr.TransactionV1Envelope{
			Tx:         txV1,
			Signatures: sigs,
		},
	}, nil
}

// BuildTransaction constructs an xdr.Transaction (V1).
func buildTransaction(spec *txSpec) (xdr.Transaction, error) {
	var tx xdr.Transaction
	if spec == nil {
		return tx, fmt.Errorf("%w: nil TxSpec", ErrInvalidTxSpec)
	}

	sourceMux, err := CoerceMuxedAccount(spec.SourceAccount)
	if err != nil {
		return tx, fmt.Errorf("transaction source account: %w", err)
	}

	fee, err := CoerceUint32(spec.Fee)
	if err != nil {
		return tx, fmt.Errorf("transaction fee: %w", err)
	}

	seqNum, err := CoerceInt64(spec.Sequence)
	if err != nil {
		return tx, fmt.Errorf("transaction sequence: %w", err)
	}

	cond, err := buildPreconditions(spec)
	if err != nil {
		return tx, err
	}

	memo, err := buildMemo(spec.Memo)
	if err != nil {
		return tx, err
	}

	resolvedOps, err := resolveRelativeBumpTo(spec.Operations, seqNum)
	if err != nil {
		return tx, err
	}
	ops, err := buildOperations(resolvedOps)
	if err != nil {
		return tx, err
	}

	ext, err := buildTransactionExt(spec.SorobanData)
	if err != nil {
		return tx, err
	}

	return xdr.Transaction{
		SourceAccount: sourceMux,
		Fee:           xdr.Uint32(fee),
		SeqNum:        xdr.SequenceNumber(seqNum),
		Cond:          cond,
		Memo:          memo,
		Operations:    ops,
		Ext:           ext,
	}, nil
}

// BuildTransactionV0 constructs an xdr.TransactionV0.
func buildTransactionV0(spec *txSpec) (xdr.TransactionV0, error) {
	var tx xdr.TransactionV0
	if spec == nil {
		return tx, fmt.Errorf("%w: nil TxSpec", ErrInvalidTxSpec)
	}

	acc, err := CoerceAccountID(spec.SourceAccount)
	if err != nil {
		return tx, fmt.Errorf("v0 transaction source account: %w", err)
	}

	fee, err := CoerceUint32(spec.Fee)
	if err != nil {
		return tx, fmt.Errorf("v0 transaction fee: %w", err)
	}

	seqNum, err := CoerceInt64(spec.Sequence)
	if err != nil {
		return tx, fmt.Errorf("v0 transaction sequence: %w", err)
	}

	var tb *xdr.TimeBounds
	if spec.TimeBounds != nil {
		minTime, err1 := CoerceUint64(spec.TimeBounds.Min)
		maxTime, err2 := CoerceUint64(spec.TimeBounds.Max)
		if err1 == nil && err2 == nil {
			tb = &xdr.TimeBounds{
				MinTime: xdr.TimePoint(minTime),
				MaxTime: xdr.TimePoint(maxTime),
			}
		}
	}
	if err := ValidateTimeBounds(tb); err != nil {
		return tx, err
	}

	memo, err := buildMemo(spec.Memo)
	if err != nil {
		return tx, err
	}

	resolvedOps, err := resolveRelativeBumpTo(spec.Operations, seqNum)
	if err != nil {
		return tx, err
	}
	ops, err := buildOperations(resolvedOps)
	if err != nil {
		return tx, err
	}

	return xdr.TransactionV0{
		SourceAccountEd25519: acc.MustEd25519(),
		Fee:                  xdr.Uint32(fee),
		SeqNum:               xdr.SequenceNumber(seqNum),
		TimeBounds:           tb,
		Memo:                 memo,
		Operations:           ops,
	}, nil
}

// BuildFeeBumpTransaction constructs an xdr.FeeBumpTransaction.
func buildFeeBumpTransaction(spec *txSpec) (xdr.FeeBumpTransaction, error) {
	var fb xdr.FeeBumpTransaction
	if spec == nil || spec.FeeBump == nil {
		return fb, fmt.Errorf("%w: missing fee_bump specification", ErrInvalidTxSpec)
	}

	feeSource, err := CoerceMuxedAccount(spec.FeeBump.FeeSource)
	if err != nil {
		return fb, fmt.Errorf("fee bump source: %w", err)
	}

	maxFee, err := CoerceInt64(spec.FeeBump.MaxFee)
	if err != nil {
		return fb, fmt.Errorf("fee bump max fee: %w", err)
	}

	var innerEnvelope xdr.FeeBumpTransactionInnerTx
	if spec.FeeBump.InnerTx != nil {
		innerTx, err := buildTransaction(spec.FeeBump.InnerTx)
		if err != nil {
			return fb, fmt.Errorf("fee bump inner transaction: %w", err)
		}
		innerSigs, err := buildSignatures(spec.FeeBump.InnerTx.Signatures)
		if err != nil {
			return fb, fmt.Errorf("fee bump inner signatures: %w", err)
		}
		innerEnvelope = xdr.FeeBumpTransactionInnerTx{
			Type: xdr.EnvelopeTypeEnvelopeTypeTx,
			V1: &xdr.TransactionV1Envelope{
				Tx:         innerTx,
				Signatures: innerSigs,
			},
		}
	} else {
		// Fallback to building inner from spec root if not nested
		innerTx, err := buildTransaction(spec)
		if err != nil {
			return fb, fmt.Errorf("fee bump inner transaction: %w", err)
		}
		innerEnvelope = xdr.FeeBumpTransactionInnerTx{
			Type: xdr.EnvelopeTypeEnvelopeTypeTx,
			V1: &xdr.TransactionV1Envelope{
				Tx: innerTx,
			},
		}
	}

	return xdr.FeeBumpTransaction{
		FeeSource: feeSource,
		Fee:       xdr.Int64(maxFee),
		InnerTx:   innerEnvelope,
	}, nil
}

func buildPreconditions(spec *txSpec) (xdr.Preconditions, error) {
	isV2 := spec.LedgerBounds != nil || spec.MinSeqNum != nil || spec.MinSeqAge != nil ||
		spec.MinSeqLedgerGap != nil || len(spec.ExtraSigners) > 0

	if isV2 {
		var tb *xdr.TimeBounds
		if spec.TimeBounds != nil {
			minTime, err1 := CoerceUint64(spec.TimeBounds.Min)
			maxTime, err2 := CoerceUint64(spec.TimeBounds.Max)
			if err1 != nil || err2 != nil {
				return xdr.Preconditions{}, fmt.Errorf("timebounds: %w", errors.Join(err1, err2))
			}
			tb = &xdr.TimeBounds{MinTime: xdr.TimePoint(minTime), MaxTime: xdr.TimePoint(maxTime)}
		}

		var lb *xdr.LedgerBounds
		if spec.LedgerBounds != nil {
			minL, err1 := CoerceUint32(spec.LedgerBounds.Min)
			maxL, err2 := CoerceUint32(spec.LedgerBounds.Max)
			if err1 != nil || err2 != nil {
				return xdr.Preconditions{}, fmt.Errorf("ledgerbounds: %w", errors.Join(err1, err2))
			}
			lb = &xdr.LedgerBounds{MinLedger: xdr.Uint32(minL), MaxLedger: xdr.Uint32(maxL)}
		}

		var minSeq *xdr.SequenceNumber
		if spec.MinSeqNum != nil {
			n, err := CoerceInt64(spec.MinSeqNum)
			if err != nil {
				return xdr.Preconditions{}, fmt.Errorf("min_seq_num: %w", err)
			}
			sn := xdr.SequenceNumber(n)
			minSeq = &sn
		}

		var minSeqAge xdr.Duration
		if spec.MinSeqAge != nil {
			n, err := CoerceUint64(spec.MinSeqAge)
			if err != nil {
				return xdr.Preconditions{}, fmt.Errorf("min_seq_age: %w", err)
			}
			minSeqAge = xdr.Duration(n)
		}

		var minSeqLedgerGap xdr.Uint32
		if spec.MinSeqLedgerGap != nil {
			n, err := CoerceUint32(spec.MinSeqLedgerGap)
			if err != nil {
				return xdr.Preconditions{}, fmt.Errorf("min_seq_ledger_gap: %w", err)
			}
			minSeqLedgerGap = xdr.Uint32(n)
		}

		var extraSigners []xdr.SignerKey
		for _, s := range spec.ExtraSigners {
			acc, err := CoerceAccountID(s)
			if err == nil {
				extraSigners = append(extraSigners, xdr.SignerKey{
					Type:    xdr.SignerKeyTypeSignerKeyTypeEd25519,
					Ed25519: acc.Ed25519,
				})
			}
		}

		preconds := xdr.Preconditions{
			Type: xdr.PreconditionTypePrecondV2,
			V2: &xdr.PreconditionsV2{
				TimeBounds:      tb,
				LedgerBounds:    lb,
				MinSeqNum:       minSeq,
				MinSeqAge:       minSeqAge,
				MinSeqLedgerGap: minSeqLedgerGap,
				ExtraSigners:    extraSigners,
			},
		}
		if err := ValidatePreconditions(&preconds); err != nil {
			return xdr.Preconditions{}, err
		}
		return preconds, nil
	}

	if spec.TimeBounds != nil {
		minTime, err1 := CoerceUint64(spec.TimeBounds.Min)
		maxTime, err2 := CoerceUint64(spec.TimeBounds.Max)
		if err1 != nil || err2 != nil {
			return xdr.Preconditions{}, fmt.Errorf("timebounds: %w", errors.Join(err1, err2))
		}
		preconds := xdr.Preconditions{
			Type: xdr.PreconditionTypePrecondTime,
			TimeBounds: &xdr.TimeBounds{
				MinTime: xdr.TimePoint(minTime),
				MaxTime: xdr.TimePoint(maxTime),
			},
		}
		if err := ValidatePreconditions(&preconds); err != nil {
			return xdr.Preconditions{}, err
		}
		return preconds, nil
	}

	return xdr.Preconditions{Type: xdr.PreconditionTypePrecondNone}, nil
}

func buildMemo(memoInput any) (xdr.Memo, error) {
	if memoInput == nil {
		return xdr.Memo{Type: xdr.MemoTypeMemoNone}, nil
	}

	switch m := memoInput.(type) {
	case string:
		if strings.EqualFold(m, "none") || m == "" {
			return xdr.Memo{Type: xdr.MemoTypeMemoNone}, nil
		}
		if len(m) > 28 {
			return xdr.Memo{}, fmt.Errorf("%w: memo text exceeds 28 bytes", ErrInvalidTxSpec)
		}
		return xdr.Memo{Type: xdr.MemoTypeMemoText, Text: &m}, nil
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		n, err := CoerceUint64(m)
		if err != nil {
			return xdr.Memo{}, err
		}
		id := xdr.Uint64(n)
		return xdr.Memo{Type: xdr.MemoTypeMemoId, Id: &id}, nil
	case map[string]any:
		typRaw, ok := m["type"]
		if !ok {
			return xdr.Memo{}, fmt.Errorf("memo object requires string 'type' field")
		}
		typ, ok := typRaw.(string)
		if !ok {
			return xdr.Memo{}, fmt.Errorf("memo 'type' must be string, got %T", typRaw)
		}
		val := m["value"]
		switch strings.ToLower(typ) {
		case "none":
			return xdr.Memo{Type: xdr.MemoTypeMemoNone}, nil
		case "text":
			s, err := CoerceString(val)
			if err != nil {
				return xdr.Memo{}, err
			}
			if len(s) > 28 {
				return xdr.Memo{}, fmt.Errorf("%w: memo text exceeds 28 bytes", ErrInvalidTxSpec)
			}
			return xdr.Memo{Type: xdr.MemoTypeMemoText, Text: &s}, nil
		case "id":
			n, err := CoerceUint64(val)
			if err != nil {
				return xdr.Memo{}, err
			}
			id := xdr.Uint64(n)
			return xdr.Memo{Type: xdr.MemoTypeMemoId, Id: &id}, nil
		case "hash":
			h, err := CoerceHash(val)
			if err != nil {
				return xdr.Memo{}, err
			}
			var hash xdr.Hash = h
			return xdr.Memo{Type: xdr.MemoTypeMemoHash, Hash: &hash}, nil
		case "return":
			h, err := CoerceHash(val)
			if err != nil {
				return xdr.Memo{}, err
			}
			var hash xdr.Hash = h
			return xdr.Memo{Type: xdr.MemoTypeMemoReturn, RetHash: &hash}, nil
		default:
			return xdr.Memo{}, fmt.Errorf("%w: unknown memo type %q", ErrInvalidTxSpec, typ)
		}
	default:
		return xdr.Memo{}, fmt.Errorf("%w: unsupported memo representation %T", ErrInvalidTxSpec, memoInput)
	}
}

// resolveRelativeBumpTo rewrites any bump_sequence operation whose bump_to is a
// relative "+N" string into an absolute sequence number by adding N to baseSeq.
func resolveRelativeBumpTo(ops []operationSpec, baseSeq int64) ([]operationSpec, error) {
	out := make([]operationSpec, len(ops))
	copy(out, ops)
	for i, op := range out {
		if strings.ToLower(strings.TrimSpace(op.Type)) != "bump_sequence" {
			continue
		}
		s, ok := op.BumpTo.(string)
		if !ok {
			continue
		}
		s = strings.TrimSpace(s)
		if !strings.HasPrefix(s, "+") {
			continue
		}
		delta, err := strconv.ParseInt(s[1:], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%w: bump_sequence relative bump_to %q: %w", ErrInvalidTxSpec, op.BumpTo, err)
		}
		if delta < 0 {
			return nil, fmt.Errorf("%w: bump_sequence relative bump_to %q: delta must not be negative", ErrInvalidTxSpec, op.BumpTo)
		}
		newSeq := baseSeq + delta
		if newSeq < baseSeq {
			return nil, fmt.Errorf("%w: bump_sequence relative offset overflows sequence number", ErrInvalidTxSpec)
		}
		out[i].BumpTo = newSeq
	}
	return out, nil
}

func buildOperations(ops []operationSpec) ([]xdr.Operation, error) {
	res := make([]xdr.Operation, len(ops))
	for i, op := range ops {
		built, err := buildOperation(op)
		if err != nil {
			return nil, fmt.Errorf("operation [%d]: %w", i, err)
		}
		res[i] = built
	}
	return res, nil
}

func buildOperation(op operationSpec) (xdr.Operation, error) {
	var operation xdr.Operation
	var source *xdr.MuxedAccount
	if op.SourceAccount != "" {
		mux, err := CoerceMuxedAccount(op.SourceAccount)
		if err != nil {
			return operation, fmt.Errorf("operation source account: %w", err)
		}
		source = &mux
	}
	operation.SourceAccount = source

	typ := strings.ToLower(strings.TrimSpace(op.Type))
	switch typ {
	case "payment":
		paymentOp, err := buildPaymentOp(map[string]any{
			"destination": op.Destination,
			"amount":      op.Amount,
			"asset":       op.Asset,
		})
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:      xdr.OperationTypePayment,
			PaymentOp: paymentOp,
		}
		return operation, nil

	case "create_account":
		dest, err := CoerceAccountID(op.Destination)
		if err != nil {
			return operation, fmt.Errorf("create_account destination: %w", err)
		}
		bal, err := CoerceAmount(op.StartingBalance)
		if err != nil {
			return operation, fmt.Errorf("create_account starting balance: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type: xdr.OperationTypeCreateAccount,
			CreateAccountOp: &xdr.CreateAccountOp{
				Destination:     dest,
				StartingBalance: xdr.Int64(bal),
			},
		}
		return operation, nil

	case "change_trust":
		opMap := map[string]any{}
		if op.Line != nil {
			opMap["line"] = op.Line
		} else if op.Asset != nil {
			opMap["asset"] = op.Asset
		}
		if op.Limit != nil {
			opMap["limit"] = op.Limit
		}
		ctOp, err := buildChangeTrustOp(opMap)
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:          xdr.OperationTypeChangeTrust,
			ChangeTrustOp: ctOp,
		}
		return operation, nil

	case "manage_data":
		name := op.DataName
		if name == "" {
			name = op.Name
		}
		val := op.DataValue
		if val == nil {
			val = op.Value
		}
		mdOp, err := buildManageDataOp(map[string]any{
			"name":  name,
			"value": val,
		})
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:         xdr.OperationTypeManageData,
			ManageDataOp: mdOp,
		}
		return operation, nil

	case "bump_sequence":
		bumpTo, err := CoerceInt64(op.BumpTo)
		if err != nil {
			return operation, fmt.Errorf("bump_sequence bump_to: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type: xdr.OperationTypeBumpSequence,
			BumpSequenceOp: &xdr.BumpSequenceOp{
				BumpTo: xdr.SequenceNumber(bumpTo),
			},
		}
		return operation, nil

	case "account_merge":
		dest, err := CoerceMuxedAccount(op.Destination)
		if err != nil {
			return operation, fmt.Errorf("account_merge destination: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type:        xdr.OperationTypeAccountMerge,
			Destination: &dest,
		}
		return operation, nil

	case "manage_buy_offer":
		buyAmt := op.BuyAmount
		if buyAmt == nil {
			buyAmt = op.Amount
		}
		mboOp, err := buildManageBuyOfferOp(map[string]any{
			"selling":    op.Selling,
			"buying":     op.Buying,
			"buy_amount": buyAmt,
			"price":      op.Price,
			"offer_id":   op.OfferID,
		})
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:             xdr.OperationTypeManageBuyOffer,
			ManageBuyOfferOp: mboOp,
		}
		return operation, nil

	case "manage_sell_offer":
		msoOp, err := buildManageSellOfferOp(map[string]any{
			"selling":  op.Selling,
			"buying":   op.Buying,
			"amount":   op.Amount,
			"price":    op.Price,
			"offer_id": op.OfferID,
		})
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:              xdr.OperationTypeManageSellOffer,
			ManageSellOfferOp: msoOp,
		}
		return operation, nil

	case "set_options":
		soMap := map[string]any{}
		if op.InflationDest != "" {
			soMap["inflation_dest"] = op.InflationDest
		}
		if op.ClearFlags != nil {
			soMap["clear_flags"] = op.ClearFlags
		}
		if op.SetFlags != nil {
			soMap["set_flags"] = op.SetFlags
		}
		if op.MasterWeight != nil {
			soMap["master_weight"] = op.MasterWeight
		}
		if op.LowThreshold != nil {
			soMap["low_threshold"] = op.LowThreshold
		}
		if op.MedThreshold != nil {
			soMap["med_threshold"] = op.MedThreshold
		}
		if op.HighThreshold != nil {
			soMap["high_threshold"] = op.HighThreshold
		}
		if op.HomeDomain != "" {
			soMap["home_domain"] = op.HomeDomain
		}
		if op.Signer != nil {
			soMap["signer"] = op.Signer
		}
		soOp, err := buildSetOptionsOp(soMap)
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:         xdr.OperationTypeSetOptions,
			SetOptionsOp: soOp,
		}
		return operation, nil

	case "extend_footprint_ttl":
		extendTo, err := CoerceUint32(op.ExtendTo)
		if err != nil {
			return operation, fmt.Errorf("extend_footprint_ttl extend_to: %w", err)
		}
		if extendTo == 0 {
			return operation, fmt.Errorf("%w: extend_footprint_ttl extend_to must be a positive uint32", ErrInvalidTxSpec)
		}
		operation.Body = xdr.OperationBody{
			Type:                 xdr.OperationTypeExtendFootprintTtl,
			ExtendFootprintTtlOp: &xdr.ExtendFootprintTtlOp{ExtendTo: xdr.Uint32(extendTo)},
		}
		return operation, nil

	case "restore_footprint":
		operation.Body = xdr.OperationBody{
			Type:               xdr.OperationTypeRestoreFootprint,
			RestoreFootprintOp: &xdr.RestoreFootprintOp{},
		}
		return operation, nil

	case "invoke_host_function", "invoke_contract":
		hostOp, err := buildInvokeHostFunctionOp(op.invokeHostFunctionSpec(typ))
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:                 xdr.OperationTypeInvokeHostFunction,
			InvokeHostFunctionOp: hostOp,
		}
		return operation, nil

	case "liquidity_pool_deposit":
		poolHash, err := CoerceHash(op.PoolID)
		if err != nil {
			return operation, fmt.Errorf("liquidity_pool_deposit pool_id: %w", err)
		}
		poolID := xdr.PoolId(poolHash)
		maxAmtA, err := CoerceAmount(op.MaxAmountA)
		if err != nil {
			return operation, fmt.Errorf("liquidity_pool_deposit max_amount_a: %w", err)
		}
		maxAmtB, err := CoerceAmount(op.MaxAmountB)
		if err != nil {
			return operation, fmt.Errorf("liquidity_pool_deposit max_amount_b: %w", err)
		}
		minPrice, err := CoercePrice(op.MinPrice)
		if err != nil {
			return operation, fmt.Errorf("liquidity_pool_deposit min_price: %w", err)
		}
		maxPrice, err := CoercePrice(op.MaxPrice)
		if err != nil {
			return operation, fmt.Errorf("liquidity_pool_deposit max_price: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type: xdr.OperationTypeLiquidityPoolDeposit,
			LiquidityPoolDepositOp: &xdr.LiquidityPoolDepositOp{
				LiquidityPoolId: poolID,
				MaxAmountA:      xdr.Int64(maxAmtA),
				MaxAmountB:      xdr.Int64(maxAmtB),
				MinPrice:        minPrice,
				MaxPrice:        maxPrice,
			},
		}
		return operation, nil

	case "liquidity_pool_withdraw":
		poolHash, err := CoerceHash(op.PoolID)
		if err != nil {
			return operation, fmt.Errorf("liquidity_pool_withdraw pool_id: %w", err)
		}
		poolID := xdr.PoolId(poolHash)
		shares, err := CoerceAmount(op.Shares)
		if err != nil {
			return operation, fmt.Errorf("liquidity_pool_withdraw shares: %w", err)
		}
		minAmtA, err := CoerceAmount(op.MinAmountA)
		if err != nil {
			return operation, fmt.Errorf("liquidity_pool_withdraw min_amount_a: %w", err)
		}
		minAmtB, err := CoerceAmount(op.MinAmountB)
		if err != nil {
			return operation, fmt.Errorf("liquidity_pool_withdraw min_amount_b: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type: xdr.OperationTypeLiquidityPoolWithdraw,
			LiquidityPoolWithdrawOp: &xdr.LiquidityPoolWithdrawOp{
				LiquidityPoolId: poolID,
				Amount:          xdr.Int64(shares),
				MinAmountA:      xdr.Int64(minAmtA),
				MinAmountB:      xdr.Int64(minAmtB),
			},
		}
		return operation, nil

	case "create_claimable_balance":
		m := map[string]any{
			"asset":     op.Asset,
			"amount":    op.Amount,
			"claimants": op.Claimants,
		}
		cbOp, err := buildClaimableBalanceOp(m)
		if err != nil {
			return operation, fmt.Errorf("create_claimable_balance: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type:                     xdr.OperationTypeCreateClaimableBalance,
			CreateClaimableBalanceOp: cbOp,
		}
		return operation, nil

	case "path_payment_strict_receive":
		ppOp, err := buildPathPaymentStrictReceiveOp(map[string]any{
			"send_asset":  op.SendAsset,
			"send_max":    op.SendMax,
			"destination": op.Destination,
			"dest_asset":  op.DestAsset,
			"dest_amount": op.DestAmount,
			"path":        op.Path,
		})
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:                       xdr.OperationTypePathPaymentStrictReceive,
			PathPaymentStrictReceiveOp: ppOp,
		}
		return operation, nil

	case "path_payment_strict_send":
		ppOp, err := buildPathPaymentStrictSendOp(map[string]any{
			"send_asset":  op.SendAsset,
			"send_amount": op.SendAmount,
			"destination": op.Destination,
			"dest_asset":  op.DestAsset,
			"dest_min":    op.DestMin,
			"path":        op.Path,
		})
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:                    xdr.OperationTypePathPaymentStrictSend,
			PathPaymentStrictSendOp: ppOp,
		}
		return operation, nil

	case "create_passive_sell_offer":
		cpoOp, err := buildCreatePassiveSellOfferOp(map[string]any{
			"selling": op.Selling,
			"buying":  op.Buying,
			"amount":  op.Amount,
			"price":   op.Price,
		})
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:                     xdr.OperationTypeCreatePassiveSellOffer,
			CreatePassiveSellOfferOp: cpoOp,
		}
		return operation, nil

	case "allow_trust":
		var assetVal any = op.AssetCode
		if op.AssetCode == "" {
			assetVal = op.Asset
		}
		atOp, err := buildAllowTrustOp(map[string]any{
			"trustor":   op.Trustor,
			"asset":     assetVal,
			"authorize": op.Authorize,
		})
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:         xdr.OperationTypeAllowTrust,
			AllowTrustOp: atOp,
		}
		return operation, nil

	case "inflation":
		operation.Body = xdr.OperationBody{
			Type: xdr.OperationTypeInflation,
		}
		return operation, nil

	case "claim_claimable_balance":
		cbOp, err := buildClaimClaimableBalanceOp(op.BalanceID)
		if err != nil {
			return operation, fmt.Errorf("claim_claimable_balance balance_id: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type:                    xdr.OperationTypeClaimClaimableBalance,
			ClaimClaimableBalanceOp: cbOp,
		}
		return operation, nil

	case "begin_sponsoring_future_reserves":
		sponsored, err := CoerceAccountID(op.SponsoredID)
		if err != nil {
			return operation, fmt.Errorf("begin_sponsoring_future_reserves sponsored_id: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type: xdr.OperationTypeBeginSponsoringFutureReserves,
			BeginSponsoringFutureReservesOp: &xdr.BeginSponsoringFutureReservesOp{
				SponsoredId: sponsored,
			},
		}
		return operation, nil

	case "end_sponsoring_future_reserves":
		operation.Body = xdr.OperationBody{
			Type: xdr.OperationTypeEndSponsoringFutureReserves,
		}
		return operation, nil

	case "revoke_sponsorship":
		rsOp, err := buildRevokeSponsorshipOp(op.LedgerKey, op.Signer)
		if err != nil {
			return operation, fmt.Errorf("revoke_sponsorship: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type:                xdr.OperationTypeRevokeSponsorship,
			RevokeSponsorshipOp: rsOp,
		}
		return operation, nil

	case "clawback":
		asset, err := CoerceAsset(op.Asset)
		if err != nil {
			return operation, fmt.Errorf("clawback asset: %w", err)
		}
		from, err := CoerceMuxedAccount(op.From)
		if err != nil {
			return operation, fmt.Errorf("clawback from: %w", err)
		}
		amt, err := CoerceAmount(op.Amount)
		if err != nil {
			return operation, fmt.Errorf("clawback amount: %w", err)
		}
		if amt <= 0 {
			return operation, fmt.Errorf("%w: clawback amount must be positive", ErrInvalidTxSpec)
		}
		operation.Body = xdr.OperationBody{
			Type: xdr.OperationTypeClawback,
			ClawbackOp: &xdr.ClawbackOp{
				Asset:  asset,
				From:   from,
				Amount: xdr.Int64(amt),
			},
		}
		return operation, nil

	case "clawback_claimable_balance":
		cbOp, err := buildClawbackClaimableBalanceOp(op.BalanceID)
		if err != nil {
			return operation, fmt.Errorf("clawback_claimable_balance balance_id: %w", err)
		}
		operation.Body = xdr.OperationBody{
			Type:                       xdr.OperationTypeClawbackClaimableBalance,
			ClawbackClaimableBalanceOp: cbOp,
		}
		return operation, nil

	case "set_trust_line_flags":
		stlfOp, err := buildSetTrustLineFlagsOp(map[string]any{
			"trustor":     op.Trustor,
			"asset":       op.Asset,
			"set_flags":   op.SetFlags,
			"clear_flags": op.ClearFlags,
		})
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:                xdr.OperationTypeSetTrustLineFlags,
			SetTrustLineFlagsOp: stlfOp,
		}
		return operation, nil

	default:
		return operation, fmt.Errorf("%w: unsupported operation type %q", ErrInvalidTxSpec, op.Type)
	}
}

// invokeHostFunctionSpec normalises an OperationSpec into the map shape accepted by
// buildInvokeHostFunctionOp. The "invoke_contract" operation type treats 'function' as the
// contract function name, while "invoke_host_function" treats it as the host function discriminant.
func (op operationSpec) invokeHostFunctionSpec(typ string) map[string]any {
	spec := make(map[string]any)
	if typ == "invoke_contract" {
		spec["contract"] = firstNonEmpty(op.Contract, op.ContractID)
		spec["function_name"] = firstNonEmpty(op.FunctionName, op.Function)
	} else {
		if op.Function != "" {
			spec["host_function_type"] = op.Function
		}
		spec["contract"] = firstNonEmpty(op.ContractID, op.Contract)
		spec["function_name"] = op.FunctionName
	}
	if op.Wasm != nil {
		spec["wasm"] = op.Wasm
	}
	if op.ContractIdPreimage != nil {
		spec["contract_id_preimage"] = op.ContractIdPreimage
	}
	if op.Executable != nil {
		spec["executable"] = op.Executable
	}
	if len(op.ConstructorArgs) > 0 {
		spec["constructor_args"] = op.ConstructorArgs
	}
	if op.Address != "" {
		spec["address"] = op.Address
	}
	if op.Salt != nil {
		spec["salt"] = op.Salt
	}
	if op.WasmHash != nil {
		spec["executable"] = map[string]any{"type": "wasm", "hash": op.WasmHash}
	}
	if len(op.Args) > 0 {
		spec["args"] = op.Args
	}
	if len(op.Auth) > 0 {
		spec["auth"] = op.Auth
	}
	return spec
}

// buildInvokeHostFunctionOp assembles an InvokeHostFunctionOp from a simplified operation map.
//
// Accepted keys:
//   - function / host_function_type: host function discriminant (defaults to invoke_contract)
//   - contract / contract_id: C... contract address to invoke
//   - function_name / function: contract function symbol
//   - args: array of ScVal literals
//   - auth: array of SorobanAuthorizationEntry specifications
func buildInvokeHostFunctionOp(spec map[string]any) (*xdr.InvokeHostFunctionOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: invoke_host_function requires an operation object", ErrInvalidTxSpec)
	}

	hostType := strings.ToLower(strings.TrimSpace(firstStringValue(spec, "host_function_type", "function_type")))
	if hostType == "" {
		if candidate := strings.ToLower(strings.TrimSpace(firstStringValue(spec, "function"))); isHostFunctionType(candidate) {
			hostType = candidate
		} else {
			hostType = "invoke_contract"
		}
	}

	var hostFn xdr.HostFunction
	switch hostType {
	case "invoke_contract":
		args, err := buildInvokeContractArgs(spec)
		if err != nil {
			return nil, err
		}
		hostFn = xdr.HostFunction{
			Type:           xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: args,
		}
	case "upload_wasm":
		wasm, err := decodeWasmSpec(spec["wasm"])
		if err != nil {
			return nil, err
		}
		hostFn = xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeUploadContractWasm,
			Wasm: &wasm,
		}
	case "create_contract", "create_contract_v2":
		preimage, err := buildContractIdPreimage(spec)
		if err != nil {
			return nil, err
		}
		executable, err := buildContractExecutable(spec["executable"])
		if err != nil {
			return nil, err
		}
		if hostType == "create_contract" {
			hostFn = xdr.HostFunction{
				Type:           xdr.HostFunctionTypeHostFunctionTypeCreateContract,
				CreateContract: &xdr.CreateContractArgs{ContractIdPreimage: preimage, Executable: executable},
			}
		} else {
			args, err := buildConstructorArgs(spec["constructor_args"])
			if err != nil {
				return nil, err
			}
			hostFn = xdr.HostFunction{
				Type: xdr.HostFunctionTypeHostFunctionTypeCreateContractV2,
				CreateContractV2: &xdr.CreateContractArgsV2{
					ContractIdPreimage: preimage,
					Executable:         executable,
					ConstructorArgs:    args,
				},
			}
		}
	default:
		return nil, fmt.Errorf("%w: unsupported host function type %q", ErrInvalidTxSpec, hostType)
	}

	auth, err := buildSorobanAuthEntries(spec["auth"])
	if err != nil {
		return nil, err
	}

	return &xdr.InvokeHostFunctionOp{HostFunction: hostFn, Auth: auth}, nil
}

func isHostFunctionType(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "invoke_contract", "create_contract", "create_contract_v2", "upload_wasm":
		return true
	}
	return false
}

func decodeWasmSpec(raw any) ([]byte, error) {
	if raw == nil {
		return nil, fmt.Errorf("%w: upload_wasm requires 'wasm'", ErrInvalidTxSpec)
	}
	switch v := raw.(type) {
	case map[string]any:
		if b := firstPresent(v, "base64", "base64_encoded"); b != nil {
			return decodeWasmBytes(b)
		}
		if b := firstPresent(v, "hex"); b != nil {
			return decodeWasmBytes(b)
		}
	}
	return decodeWasmBytes(raw)
}

func decodeWasmBytes(raw any) ([]byte, error) {
	s, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("%w: wasm must be a base64 or hex string", ErrInvalidTxSpec)
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s = s[2:]
		if b, err := hex.DecodeString(s); err == nil {
			return b, nil
		}
	}
	if isHexString(s) {
		if b, err := hex.DecodeString(s); err == nil {
			return b, nil
		}
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return nil, fmt.Errorf("%w: wasm is neither valid base64 nor hex", ErrInvalidTxSpec)
}

func isHexString(s string) bool {
	if s == "" || len(s)%2 != 0 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

func buildContractIdPreimage(spec map[string]any) (xdr.ContractIdPreimage, error) {
	raw := firstPresent(spec, "contract_id_preimage", "contractIdPreimage", "preimage")
	if raw == nil {
		raw = spec
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return xdr.ContractIdPreimage{}, fmt.Errorf("%w: contract_id_preimage must be an object", ErrInvalidTxSpec)
	}
	if assetRaw := firstPresent(m, "from_asset", "fromAsset", "asset"); assetRaw != nil {
		asset, err := CoerceAsset(assetRaw)
		if err != nil {
			return xdr.ContractIdPreimage{}, fmt.Errorf("%w: contract_id_preimage asset: %w", ErrInvalidTxSpec, err)
		}
		return xdr.ContractIdPreimage{Type: xdr.ContractIdPreimageTypeContractIdPreimageFromAsset, FromAsset: &asset}, nil
	}
	fromAddress := firstPresent(m, "from_address", "fromAddress")
	if nested, ok := fromAddress.(map[string]any); ok {
		m = nested
	}
	addressRaw := firstPresent(m, "address", "account", "deployer")
	if addressRaw == nil {
		return xdr.ContractIdPreimage{}, fmt.Errorf("%w: contract_id_preimage requires 'address'", ErrInvalidTxSpec)
	}
	address, err := ParseScAddress(addressRaw)
	if err != nil {
		return xdr.ContractIdPreimage{}, fmt.Errorf("%w: contract_id_preimage address: %w", ErrInvalidTxSpec, err)
	}
	saltRaw := firstPresent(m, "salt")
	if saltRaw == nil {
		return xdr.ContractIdPreimage{}, fmt.Errorf("%w: contract_id_preimage requires 'salt'", ErrInvalidTxSpec)
	}
	saltBytes, err := decodeFixedBytes(saltRaw, 32)
	if err != nil {
		return xdr.ContractIdPreimage{}, fmt.Errorf("%w: contract_id_preimage salt: %w", ErrInvalidTxSpec, err)
	}
	var salt xdr.Uint256
	copy(salt[:], saltBytes)
	return xdr.ContractIdPreimage{
		Type:        xdr.ContractIdPreimageTypeContractIdPreimageFromAddress,
		FromAddress: &xdr.ContractIdPreimageFromAddress{Address: address, Salt: salt},
	}, nil
}

func decodeFixedBytes(raw any, size int) ([]byte, error) {
	s, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("expected string")
	}
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	var b []byte
	var err error
	if isHexString(s) {
		b, err = hex.DecodeString(s)
	} else {
		b, err = base64.StdEncoding.DecodeString(s)
		if err != nil {
			b, err = base64.RawStdEncoding.DecodeString(s)
		}
	}
	if err != nil {
		return nil, err
	}
	if len(b) != size {
		return nil, fmt.Errorf("got %d bytes, want %d", len(b), size)
	}
	return b, nil
}

func buildContractExecutable(raw any) (xdr.ContractExecutable, error) {
	if raw == nil {
		return xdr.ContractExecutable{}, fmt.Errorf("%w: create_contract requires 'executable'", ErrInvalidTxSpec)
	}
	if s, ok := raw.(string); ok {
		exec, err := parseContractExecutableInput(s)
		if err != nil {
			return xdr.ContractExecutable{}, fmt.Errorf("%w: executable: %w", ErrInvalidTxSpec, err)
		}
		return exec, nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return xdr.ContractExecutable{}, fmt.Errorf("%w: executable must be a string or object", ErrInvalidTxSpec)
	}
	typ := strings.ToLower(strings.TrimSpace(fmt.Sprint(firstPresentValue(m, "type"))))
	hashRaw := firstPresent(m, "hash", "wasm_hash", "wasmHash")
	if typ == "stellar_asset" || typ == "stellar_asset_contract" {
		return xdr.ContractExecutable{Type: xdr.ContractExecutableTypeContractExecutableStellarAsset}, nil
	}
	if typ == "" || typ == "wasm" {
		if hashRaw == nil {
			return xdr.ContractExecutable{}, fmt.Errorf("%w: wasm executable requires 'hash'", ErrInvalidTxSpec)
		}
		hashBytes, err := decodeFixedBytes(hashRaw, 32)
		if err != nil {
			return xdr.ContractExecutable{}, fmt.Errorf("%w: wasm executable hash: %w", ErrInvalidTxSpec, err)
		}
		var hash xdr.Hash
		copy(hash[:], hashBytes)
		return xdr.ContractExecutable{Type: xdr.ContractExecutableTypeContractExecutableWasm, WasmHash: &hash}, nil
	}
	return xdr.ContractExecutable{}, fmt.Errorf("%w: unsupported executable type %q", ErrInvalidTxSpec, typ)
}

func firstPresentValue(m map[string]any, keys ...string) any {
	return firstPresent(m, keys...)
}

func buildConstructorArgs(raw any) ([]xdr.ScVal, error) {
	if raw == nil {
		return nil, nil
	}
	items, err := coerceToSlice(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: constructor_args must be an array", ErrInvalidTxSpec)
	}
	args := make([]xdr.ScVal, len(items))
	for i, item := range items {
		arg, err := BuildScVal(item)
		if err != nil {
			return nil, fmt.Errorf("%w: constructor_args[%d]: %w", ErrInvalidTxSpec, i, err)
		}
		args[i] = arg
	}
	return args, nil
}

func buildInvokeContractArgs(spec map[string]any) (*xdr.InvokeContractArgs, error) {
	contractVal := firstPresent(spec, "contract", "contract_id", "contractId")
	if contractVal == nil {
		return nil, fmt.Errorf("%w: invoke_contract requires a 'contract' or 'contract_id' address", ErrInvalidTxSpec)
	}
	addr, err := ParseScAddress(contractVal)
	if err != nil {
		return nil, fmt.Errorf("%w: invoke_contract contract: %w", ErrInvalidTxSpec, err)
	}
	if addr.Type != xdr.ScAddressTypeScAddressTypeContract {
		return nil, fmt.Errorf("%w: invoke_contract 'contract' must be a C... contract address", ErrInvalidTxSpec)
	}

	name := contractFunctionName(spec)
	if name == "" {
		return nil, fmt.Errorf("%w: invoke_contract requires a 'function' name", ErrInvalidTxSpec)
	}
	if len(name) > 32 {
		return nil, fmt.Errorf("%w: invoke_contract function %q exceeds the 32 character ScSymbol limit", ErrInvalidTxSpec, name)
	}

	args := make([]xdr.ScVal, 0)
	if rawArgs, ok := spec["args"]; ok && rawArgs != nil {
		items, ok := rawArgs.([]any)
		if !ok {
			return nil, fmt.Errorf("%w: invoke_contract 'args' must be an array, got %T", ErrInvalidTxSpec, rawArgs)
		}
		args = make([]xdr.ScVal, len(items))
		for i, item := range items {
			scVal, err := BuildScVal(item)
			if err != nil {
				return nil, fmt.Errorf("%w: invoke_contract arg [%d]: %w", ErrInvalidTxSpec, i, err)
			}
			args[i] = scVal
		}
	}

	return &xdr.InvokeContractArgs{
		ContractAddress: addr,
		FunctionName:    xdr.ScSymbol(name),
		Args:            args,
	}, nil
}

// contractFunctionName resolves the contract function symbol, ignoring a 'function'
// value that actually names a host function discriminant.
func contractFunctionName(spec map[string]any) string {
	if name := strings.TrimSpace(firstStringValue(spec, "function_name", "functionName")); name != "" {
		return name
	}
	name := strings.TrimSpace(firstStringValue(spec, "function", "name"))
	if isHostFunctionType(name) {
		return ""
	}
	return name
}

func buildSorobanAuthEntries(raw any) ([]xdr.SorobanAuthorizationEntry, error) {
	if raw == nil {
		return nil, nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("%w: invoke_host_function 'auth' must be an array, got %T", ErrInvalidTxSpec, raw)
	}
	entries := make([]xdr.SorobanAuthorizationEntry, len(items))
	for i, item := range items {
		switch v := item.(type) {
		case xdr.SorobanAuthorizationEntry:
			entries[i] = v
		case *xdr.SorobanAuthorizationEntry:
			if v == nil {
				return nil, fmt.Errorf("%w: auth entry [%d] is nil", ErrInvalidTxSpec, i)
			}
			entries[i] = *v
		case map[string]any:
			entry, err := buildSorobanAuthorizationEntry(v)
			if err != nil {
				return nil, fmt.Errorf("auth entry [%d]: %w", i, err)
			}
			entries[i] = *entry
		default:
			return nil, fmt.Errorf("%w: auth entry [%d] must be an object, got %T", ErrInvalidTxSpec, i, item)
		}
	}
	return entries, nil
}

// BuildSorobanAuthorizationEntry constructs a SorobanAuthorizationEntry from a simplified map.
// The map holds "credentials" (see BuildSorobanCredentials) and "root_invocation"; omitted
// credentials default to source-account credentials.
func buildSorobanAuthorizationEntry(spec map[string]any) (*xdr.SorobanAuthorizationEntry, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: authorization entry must be an object", ErrInvalidTxSpec)
	}

	creds, err := buildEntryCredentials(firstPresent(spec, "credentials", "Credentials"))
	if err != nil {
		return nil, fmt.Errorf("%w: credentials: %w", ErrInvalidTxSpec, err)
	}

	invocation := firstPresent(spec, "root_invocation", "rootInvocation", "invocation")
	if invocation == nil {
		return nil, fmt.Errorf("%w: authorization entry requires 'root_invocation'", ErrInvalidTxSpec)
	}
	root, err := buildSorobanAuthorizedInvocation(invocation)
	if err != nil {
		return nil, fmt.Errorf("root_invocation: %w", err)
	}

	return &xdr.SorobanAuthorizationEntry{Credentials: *creds, RootInvocation: *root}, nil
}

func buildEntryCredentials(raw any) (*xdr.SorobanCredentials, error) {
	switch v := raw.(type) {
	case nil:
		return &xdr.SorobanCredentials{Type: xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount}, nil
	case string:
		return BuildSorobanCredentials(map[string]any{"type": v})
	case map[string]any:
		return BuildSorobanCredentials(v)
	case xdr.SorobanCredentials:
		return &v, nil
	case *xdr.SorobanCredentials:
		if v == nil {
			return nil, fmt.Errorf("%w: nil *xdr.SorobanCredentials", ErrInvalidTxSpec)
		}
		return v, nil
	default:
		return nil, fmt.Errorf("%w: unsupported credentials representation %T", ErrInvalidTxSpec, raw)
	}
}

func buildSorobanAuthorizedInvocation(raw any) (*xdr.SorobanAuthorizedInvocation, error) {
	spec, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: invocation must be an object, got %T", ErrInvalidTxSpec, raw)
	}

	args, err := buildInvokeContractArgs(spec)
	if err != nil {
		return nil, err
	}

	var subSpecs []any
	if rawSubs := firstPresent(spec, "sub_invocations", "subInvocations"); rawSubs != nil {
		items, ok := rawSubs.([]any)
		if !ok {
			return nil, fmt.Errorf("%w: 'sub_invocations' must be an array, got %T", ErrInvalidTxSpec, rawSubs)
		}
		subSpecs = items
	}

	subs := make([]xdr.SorobanAuthorizedInvocation, len(subSpecs))
	for i, sub := range subSpecs {
		built, err := buildSorobanAuthorizedInvocation(sub)
		if err != nil {
			return nil, fmt.Errorf("sub_invocation [%d]: %w", i, err)
		}
		subs[i] = *built
	}

	return &xdr.SorobanAuthorizedInvocation{
		Function: xdr.SorobanAuthorizedFunction{
			Type:       xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeContractFn,
			ContractFn: args,
		},
		SubInvocations: subs,
	}, nil
}

// firstNonEmpty returns the first value that is not blank.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// buildPaymentOp builds an xdr.PaymentOp from the intuitive JSON template
// `lens encode` accepts.
func buildPaymentOp(spec map[string]any) (*xdr.PaymentOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: payment operation requires 'destination'", ErrInvalidTxSpec)
	}

	destination := spec["destination"]
	if destination == nil {
		return nil, fmt.Errorf("%w: payment operation requires 'destination'", ErrInvalidTxSpec)
	}
	if text, ok := destination.(string); ok && strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("%w: payment operation requires 'destination'", ErrInvalidTxSpec)
	}
	dest, err := CoerceMuxedAccount(destination)
	if err != nil {
		return nil, fmt.Errorf("payment destination: %w", err)
	}

	amtVal := spec["amount"]
	if amtVal == nil {
		return nil, fmt.Errorf("%w: payment operation requires 'amount'", ErrInvalidTxSpec)
	}
	stroops, err := CoerceAmount(amtVal)
	if err != nil {
		return nil, fmt.Errorf("payment amount: %w", err)
	}

	asset := xdr.Asset{Type: xdr.AssetTypeAssetTypeNative}
	if raw, ok := spec["asset"]; ok && raw != nil {
		parsed, err := CoerceAsset(raw)
		if err != nil {
			return nil, fmt.Errorf("payment asset: %w", err)
		}
		asset = parsed
	}

	return &xdr.PaymentOp{
		Destination: dest,
		Asset:       asset,
		Amount:      xdr.Int64(stroops),
	}, nil
}

func buildSignatures(specs []signatureSpec) ([]xdr.DecoratedSignature, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	res := make([]xdr.DecoratedSignature, len(specs))
	for i, s := range specs {
		sigBytes, err := CoerceBytes(s.Signature)
		if err != nil {
			return nil, fmt.Errorf("signature [%d]: %w", i, err)
		}
		var hint xdr.SignatureHint
		if s.Hint != "" {
			hintBytes, err := CoerceBytes(s.Hint)
			if err == nil && len(hintBytes) == 4 {
				copy(hint[:], hintBytes)
			}
		}
		res[i] = xdr.DecoratedSignature{
			Hint:      hint,
			Signature: xdr.Signature(sigBytes),
		}
	}
	return res, nil
}

func buildTransactionExt(spec *sorobanDataSpec) (xdr.TransactionExt, error) {
	if spec == nil {
		return xdr.TransactionExt{V: 0}, nil
	}
	var resourceFee int64
	if spec.ResourceFee != nil {
		rf, err := CoerceInt64(spec.ResourceFee)
		if err != nil {
			return xdr.TransactionExt{}, fmt.Errorf("soroban_data resource_fee: %w", err)
		}
		resourceFee = rf
	}
	var diskRead uint32
	if spec.DiskReadBytes != nil {
		dr, err := CoerceUint32(spec.DiskReadBytes)
		if err != nil {
			return xdr.TransactionExt{}, fmt.Errorf("soroban_data disk_read_bytes: %w", err)
		}
		diskRead = dr
	}
	var writeBytes uint32
	if spec.WriteBytes != nil {
		wb, err := CoerceUint32(spec.WriteBytes)
		if err != nil {
			return xdr.TransactionExt{}, fmt.Errorf("soroban_data write_bytes: %w", err)
		}
		writeBytes = wb
	}
	var instructions uint32
	if spec.Instructions != nil {
		ins, err := CoerceUint32(spec.Instructions)
		if err != nil {
			return xdr.TransactionExt{}, fmt.Errorf("soroban_data instructions: %w", err)
		}
		instructions = ins
	}

	readOnly := make([]xdr.LedgerKey, 0, len(spec.ReadOnly))
	for i, entry := range spec.ReadOnly {
		key, err := parseLedgerKeyEntry(entry)
		if err != nil {
			return xdr.TransactionExt{}, fmt.Errorf("soroban_data read_only[%d]: %w", i, err)
		}
		readOnly = append(readOnly, key)
	}
	readWrite := make([]xdr.LedgerKey, 0, len(spec.ReadWrite))
	for i, entry := range spec.ReadWrite {
		key, err := parseLedgerKeyEntry(entry)
		if err != nil {
			return xdr.TransactionExt{}, fmt.Errorf("soroban_data read_write[%d]: %w", i, err)
		}
		readWrite = append(readWrite, key)
	}

	dataExt := xdr.SorobanTransactionDataExt{V: 0}
	if len(spec.ArchivedEntries) > 0 {
		archived := make([]xdr.Uint32, len(spec.ArchivedEntries))
		for i, idx := range spec.ArchivedEntries {
			archived[i] = xdr.Uint32(idx)
		}
		dataExt = xdr.SorobanTransactionDataExt{
			V: 1,
			ResourceExt: &xdr.SorobanResourcesExtV0{
				ArchivedSorobanEntries: archived,
			},
		}
	}

	return xdr.TransactionExt{
		V: 1,
		SorobanData: &xdr.SorobanTransactionData{
			Ext:         dataExt,
			ResourceFee: xdr.Int64(resourceFee),
			Resources: xdr.SorobanResources{
				Footprint: xdr.LedgerFootprint{
					ReadOnly:  readOnly,
					ReadWrite: readWrite,
				},
				Instructions:  xdr.Uint32(instructions),
				DiskReadBytes: xdr.Uint32(diskRead),
				WriteBytes:    xdr.Uint32(writeBytes),
			},
		},
	}, nil
}

// parseLedgerKeyEntry decodes one footprint entry. Entries are base64 XDR, or
// the structured JSON form supported by encode for LedgerKey.
func parseLedgerKeyEntry(entry string) (xdr.LedgerKey, error) {
	var key xdr.LedgerKey
	trimmed := strings.TrimSpace(entry)
	if trimmed == "" {
		return key, fmt.Errorf("%w: empty ledger key", ErrInvalidTxSpec)
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		var value any
		if err := decodeJSONNumberValue([]byte(trimmed), &value); err != nil {
			return key, fmt.Errorf("%w: %w", ErrInvalidTxSpec, err)
		}
		encoded, err := EncodeJSONValue("LedgerKey", value)
		if err != nil {
			return key, err
		}
		trimmed = encoded
	}
	raw, err := decodeBase64(trimmed)
	if err != nil {
		return key, err
	}
	if err := unmarshalXDR(raw, &key, "LedgerKey"); err != nil {
		return key, err
	}
	return key, nil
}

func unmarshalTxSpecFromMap(m map[string]any) (*txSpec, error) {
	if opsRaw, ok := m["operations"].([]any); ok {
		normalized := make([]any, len(opsRaw))
		for i, item := range opsRaw {
			if opMap, ok := item.(map[string]any); ok {
				normalized[i] = normalizeOperationMap(opMap)
			} else {
				normalized[i] = item
			}
		}
		mCopy := make(map[string]any, len(m))
		for k, v := range m {
			mCopy[k] = v
		}
		mCopy["operations"] = normalized
		m = mCopy
	}

	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	var spec txSpec
	if err := decodeJSONNumberValue(encoded, &spec); err != nil {
		return nil, err
	}
	// Fallbacks for alternate property casings
	if spec.SourceAccount == "" {
		if s, ok := m["sourceAccount"].(string); ok {
			spec.SourceAccount = s
		} else if s, ok := m["source"].(string); ok {
			spec.SourceAccount = s
		}
	}
	if spec.Sequence == nil {
		if seq, ok := m["seqNum"]; ok {
			spec.Sequence = seq
		} else if seq, ok := m["sequenceNumber"]; ok {
			spec.Sequence = seq
		}
	}
	return &spec, nil
}

// BuildClaimableBalanceOp constructs an xdr.CreateClaimableBalanceOp from a JSON specification map.
func internalBuildClaimableBalanceOp(spec map[string]any) (*xdr.CreateClaimableBalanceOp, error) {
	return buildClaimableBalanceOp(spec)
}

func buildClaimableBalanceOp(spec map[string]any) (*xdr.CreateClaimableBalanceOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: missing create_claimable_balance spec", ErrInvalidTxSpec)
	}

	astVal := spec["asset"]
	var ast xdr.Asset
	if astVal == nil || astVal == "" || astVal == "native" {
		ast = xdr.Asset{Type: xdr.AssetTypeAssetTypeNative}
	} else {
		a, err := CoerceAsset(astVal)
		if err != nil {
			return nil, fmt.Errorf("claimable balance asset: %w", err)
		}
		ast = a
	}

	amtVal, ok := spec["amount"]
	if !ok || amtVal == nil {
		return nil, fmt.Errorf("%w: missing amount for create_claimable_balance", ErrInvalidTxSpec)
	}
	amt, err := CoerceAmount(amtVal)
	if err != nil {
		return nil, fmt.Errorf("claimable balance amount: %w", err)
	}

	claimantsRaw, ok := spec["claimants"]
	if !ok || claimantsRaw == nil {
		return nil, fmt.Errorf("%w: missing claimants for create_claimable_balance", ErrInvalidTxSpec)
	}

	claimantsSlice, err := coerceToSlice(claimantsRaw)
	if err != nil {
		return nil, fmt.Errorf("claimable balance claimants: %w", err)
	}
	if len(claimantsSlice) == 0 {
		return nil, fmt.Errorf("%w: at least one claimant required", ErrInvalidTxSpec)
	}
	if len(claimantsSlice) > 10 {
		return nil, fmt.Errorf("%w: claimants count %d exceeds maximum of 10", ErrInvalidTxSpec, len(claimantsSlice))
	}

	claimants := make([]xdr.Claimant, len(claimantsSlice))
	for i, c := range claimantsSlice {
		switch cv := c.(type) {
		case string:
			acc, err := CoerceAccountID(cv)
			if err != nil {
				return nil, fmt.Errorf("claimant [%d] destination: %w", i, err)
			}
			claimants[i] = xdr.Claimant{
				Type: xdr.ClaimantTypeClaimantTypeV0,
				V0: &xdr.ClaimantV0{
					Destination: acc,
					Predicate:   xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateUnconditional},
				},
			}
		case map[string]any:
			destRaw, ok := cv["destination"]
			if !ok || destRaw == nil {
				return nil, fmt.Errorf("%w: claimant [%d] missing destination", ErrInvalidTxSpec, i)
			}
			destStr, err := CoerceString(destRaw)
			if err != nil {
				return nil, fmt.Errorf("claimant [%d] destination: %w", i, err)
			}
			acc, err := CoerceAccountID(destStr)
			if err != nil {
				return nil, fmt.Errorf("claimant [%d] destination: %w", i, err)
			}

			predSpec := cv["predicate"]
			pred, err := buildClaimPredicate(predSpec)
			if err != nil {
				return nil, fmt.Errorf("claimant [%d] predicate: %w", i, err)
			}

			claimants[i] = xdr.Claimant{
				Type: xdr.ClaimantTypeClaimantTypeV0,
				V0: &xdr.ClaimantV0{
					Destination: acc,
					Predicate:   pred,
				},
			}
		default:
			return nil, fmt.Errorf("%w: unsupported claimant representation %T at index %d", ErrInvalidTxSpec, c, i)
		}
	}

	return &xdr.CreateClaimableBalanceOp{
		Asset:     ast,
		Amount:    xdr.Int64(amt),
		Claimants: claimants,
	}, nil
}

// BuildClaimPredicate parses a JSON specification into a validated xdr.ClaimPredicate.
func internalBuildClaimPredicate(spec any) (xdr.ClaimPredicate, error) {
	return buildClaimPredicate(spec)
}

func buildClaimPredicate(spec any) (xdr.ClaimPredicate, error) {
	pred, err := parseClaimPredicate(spec)
	if err != nil {
		return xdr.ClaimPredicate{}, err
	}
	if err := ValidateClaimPredicate(pred); err != nil {
		return xdr.ClaimPredicate{}, err
	}
	return pred, nil
}

func parseClaimPredicate(spec any) (xdr.ClaimPredicate, error) {
	if spec == nil {
		return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateUnconditional}, nil
	}

	switch s := spec.(type) {
	case string:
		str := strings.TrimSpace(s)
		if strings.EqualFold(str, "unconditional") || str == "" {
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateUnconditional}, nil
		}
		pred, err := ParseClaimPredicate(str)
		if err != nil {
			return xdr.ClaimPredicate{}, fmt.Errorf("%w: %w", ErrInvalidTxSpec, err)
		}
		return pred, nil

	case xdr.ClaimPredicate:
		return s, nil

	case map[string]any:
		if _, ok := s["unconditional"]; ok {
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateUnconditional}, nil
		}

		if val, ok := s["before_time"]; ok {
			abs, err := CoerceInt64(val)
			if err != nil {
				return xdr.ClaimPredicate{}, fmt.Errorf("before_time: %w", err)
			}
			v := xdr.Int64(abs)
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime, AbsBefore: &v}, nil
		}
		if val, ok := s["before_absolute_time"]; ok {
			abs, err := CoerceInt64(val)
			if err != nil {
				return xdr.ClaimPredicate{}, fmt.Errorf("before_absolute_time: %w", err)
			}
			v := xdr.Int64(abs)
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime, AbsBefore: &v}, nil
		}
		if val, ok := s["abs_before"]; ok {
			abs, err := CoerceInt64(val)
			if err != nil {
				return xdr.ClaimPredicate{}, fmt.Errorf("abs_before: %w", err)
			}
			v := xdr.Int64(abs)
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime, AbsBefore: &v}, nil
		}

		if val, ok := s["before_relative_time"]; ok {
			rel, err := CoerceInt64(val)
			if err != nil {
				return xdr.ClaimPredicate{}, fmt.Errorf("before_relative_time: %w", err)
			}
			v := xdr.Int64(rel)
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeRelativeTime, RelBefore: &v}, nil
		}
		if val, ok := s["rel_before"]; ok {
			rel, err := CoerceInt64(val)
			if err != nil {
				return xdr.ClaimPredicate{}, fmt.Errorf("rel_before: %w", err)
			}
			v := xdr.Int64(rel)
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeRelativeTime, RelBefore: &v}, nil
		}

		if val, ok := s["after_time"]; ok {
			abs, err := CoerceInt64(val)
			if err != nil {
				return xdr.ClaimPredicate{}, fmt.Errorf("after_time: %w", err)
			}
			v := xdr.Int64(abs)
			inner := xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime, AbsBefore: &v}
			innerPtr := &inner
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateNot, NotPredicate: &innerPtr}, nil
		}
		if val, ok := s["after_absolute_time"]; ok {
			abs, err := CoerceInt64(val)
			if err != nil {
				return xdr.ClaimPredicate{}, fmt.Errorf("after_absolute_time: %w", err)
			}
			v := xdr.Int64(abs)
			inner := xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime, AbsBefore: &v}
			innerPtr := &inner
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateNot, NotPredicate: &innerPtr}, nil
		}
		if val, ok := s["after_relative_time"]; ok {
			rel, err := CoerceInt64(val)
			if err != nil {
				return xdr.ClaimPredicate{}, fmt.Errorf("after_relative_time: %w", err)
			}
			v := xdr.Int64(rel)
			inner := xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeRelativeTime, RelBefore: &v}
			innerPtr := &inner
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateNot, NotPredicate: &innerPtr}, nil
		}

		if val, ok := s["not"]; ok {
			inner, err := parseClaimPredicate(val)
			if err != nil {
				return xdr.ClaimPredicate{}, fmt.Errorf("not predicate: %w", err)
			}
			innerPtr := &inner
			return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateNot, NotPredicate: &innerPtr}, nil
		}

		if val, ok := s["and"]; ok {
			return parseCompoundPredicate(xdr.ClaimPredicateTypeClaimPredicateAnd, val)
		}
		if val, ok := s["or"]; ok {
			return parseCompoundPredicate(xdr.ClaimPredicateTypeClaimPredicateOr, val)
		}

		if typRaw, ok := s["type"]; ok {
			if typ, ok := typRaw.(string); ok {
				switch strings.ToLower(typ) {
				case "unconditional":
					return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateUnconditional}, nil
				case "before_absolute_time", "before_time":
					val := s["value"]
					if val == nil {
						val = s["abs_before"]
					}
					abs, err := CoerceInt64(val)
					if err != nil {
						return xdr.ClaimPredicate{}, fmt.Errorf("before_time: %w", err)
					}
					v := xdr.Int64(abs)
					return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime, AbsBefore: &v}, nil
				case "before_relative_time":
					val := s["value"]
					if val == nil {
						val = s["rel_before"]
					}
					rel, err := CoerceInt64(val)
					if err != nil {
						return xdr.ClaimPredicate{}, fmt.Errorf("before_relative_time: %w", err)
					}
					v := xdr.Int64(rel)
					return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeRelativeTime, RelBefore: &v}, nil
				case "after_absolute_time", "after_time":
					val := s["value"]
					if val == nil {
						val = s["abs_before"]
					}
					abs, err := CoerceInt64(val)
					if err != nil {
						return xdr.ClaimPredicate{}, fmt.Errorf("after_time: %w", err)
					}
					v := xdr.Int64(abs)
					inner := xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime, AbsBefore: &v}
					innerPtr := &inner
					return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateNot, NotPredicate: &innerPtr}, nil
				case "not":
					val := s["predicate"]
					if val == nil {
						val = s["value"]
					}
					inner, err := parseClaimPredicate(val)
					if err != nil {
						return xdr.ClaimPredicate{}, fmt.Errorf("not: %w", err)
					}
					innerPtr := &inner
					return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateNot, NotPredicate: &innerPtr}, nil
				case "and":
					val := s["predicates"]
					if val == nil {
						val = s["value"]
					}
					return parseCompoundPredicate(xdr.ClaimPredicateTypeClaimPredicateAnd, val)
				case "or":
					val := s["predicates"]
					if val == nil {
						val = s["value"]
					}
					return parseCompoundPredicate(xdr.ClaimPredicateTypeClaimPredicateOr, val)
				}
			}
		}

		return xdr.ClaimPredicate{}, fmt.Errorf("%w: unrecognized claim predicate map: %v", ErrInvalidTxSpec, s)

	case []any:
		return parseCompoundPredicate(xdr.ClaimPredicateTypeClaimPredicateAnd, s)

	default:
		return xdr.ClaimPredicate{}, fmt.Errorf("%w: unsupported predicate specification %T", ErrInvalidTxSpec, spec)
	}
}

func parseCompoundPredicate(opType xdr.ClaimPredicateType, val any) (xdr.ClaimPredicate, error) {
	slice, err := coerceToSlice(val)
	if err != nil {
		return xdr.ClaimPredicate{}, fmt.Errorf("%w: compound predicate requires array of predicates", ErrInvalidTxSpec)
	}
	if len(slice) == 0 {
		return xdr.ClaimPredicate{}, fmt.Errorf("%w: compound predicate array cannot be empty", ErrInvalidTxSpec)
	}
	if len(slice) == 1 {
		return parseClaimPredicate(slice[0])
	}
	if len(slice) == 2 {
		left, err := parseClaimPredicate(slice[0])
		if err != nil {
			return xdr.ClaimPredicate{}, fmt.Errorf("child [0]: %w", err)
		}
		right, err := parseClaimPredicate(slice[1])
		if err != nil {
			return xdr.ClaimPredicate{}, fmt.Errorf("child [1]: %w", err)
		}
		children := []xdr.ClaimPredicate{left, right}
		if opType == xdr.ClaimPredicateTypeClaimPredicateAnd {
			return xdr.ClaimPredicate{Type: opType, AndPredicates: &children}, nil
		}
		return xdr.ClaimPredicate{Type: opType, OrPredicates: &children}, nil
	}

	// For > 2 predicates, fold from right to left into binary tree
	sub, err := parseCompoundPredicate(opType, slice[1:])
	if err != nil {
		return xdr.ClaimPredicate{}, err
	}
	first, err := parseClaimPredicate(slice[0])
	if err != nil {
		return xdr.ClaimPredicate{}, fmt.Errorf("child [0]: %w", err)
	}
	children := []xdr.ClaimPredicate{first, sub}
	if opType == xdr.ClaimPredicateTypeClaimPredicateAnd {
		return xdr.ClaimPredicate{Type: opType, AndPredicates: &children}, nil
	}
	return xdr.ClaimPredicate{Type: opType, OrPredicates: &children}, nil
}

func coerceToSlice(val any) ([]any, error) {
	if val == nil {
		return nil, nil
	}
	switch v := val.(type) {
	case []any:
		return v, nil
	case []string:
		res := make([]any, len(v))
		for i, s := range v {
			res[i] = s
		}
		return res, nil
	case []map[string]any:
		res := make([]any, len(v))
		for i, m := range v {
			res[i] = m
		}
		return res, nil
	}
	rv := reflect.ValueOf(val)
	if rv.Kind() == reflect.Slice {
		n := rv.Len()
		res := make([]any, n)
		for i := 0; i < n; i++ {
			res[i] = rv.Index(i).Interface()
		}
		return res, nil
	}
	return nil, fmt.Errorf("expected slice, got %T", val)
}

// BuildOperation builds an xdr.Operation from a generic JSON-like operation map.
func internalBuildOperation(spec map[string]any) (xdr.Operation, error) {
	var operation xdr.Operation
	if spec == nil {
		return operation, fmt.Errorf("%w: nil operation specification", ErrInvalidTxSpec)
	}

	if src := firstPresent(spec, "source_account", "sourceAccount", "source"); src != nil {
		mux, err := CoerceMuxedAccount(src)
		if err != nil {
			return operation, fmt.Errorf("operation source account: %w", err)
		}
		operation.SourceAccount = &mux
	}

	var typRaw string
	if s, ok := spec["type"].(string); ok {
		typRaw = s
	}
	typ := strings.ToLower(strings.TrimSpace(typRaw))
	switch typ {
	case "payment":
		paymentOp, err := buildPaymentOp(spec)
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:      xdr.OperationTypePayment,
			PaymentOp: paymentOp,
		}
		return operation, nil
	case "manage_data":
		mdOp, err := buildManageDataOp(spec)
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:         xdr.OperationTypeManageData,
			ManageDataOp: mdOp,
		}
		return operation, nil
	case "manage_sell_offer":
		msoOp, err := buildManageSellOfferOp(spec)
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:              xdr.OperationTypeManageSellOffer,
			ManageSellOfferOp: msoOp,
		}
		return operation, nil
	case "manage_buy_offer":
		mboOp, err := buildManageBuyOfferOp(spec)
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:             xdr.OperationTypeManageBuyOffer,
			ManageBuyOfferOp: mboOp,
		}
		return operation, nil
	case "set_options":
		soOp, err := buildSetOptionsOp(spec)
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:         xdr.OperationTypeSetOptions,
			SetOptionsOp: soOp,
		}
		return operation, nil
	case "change_trust":
		ctOp, err := buildChangeTrustOp(spec)
		if err != nil {
			return operation, err
		}
		operation.Body = xdr.OperationBody{
			Type:          xdr.OperationTypeChangeTrust,
			ChangeTrustOp: ctOp,
		}
		return operation, nil
	default:
		norm := normalizeOperationMap(spec)
		raw, err := json.Marshal(norm)
		if err != nil {
			return operation, err
		}
		var opSpec operationSpec
		if err := decodeJSONNumberValue(raw, &opSpec); err != nil {
			return operation, err
		}
		return buildOperation(opSpec)
	}
}

func buildManageDataOp(spec map[string]any) (*xdr.ManageDataOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil manage_data spec", ErrInvalidTxSpec)
	}
	nameRaw := firstPresent(spec, "name", "data_name", "dataName")
	var name string
	if s, ok := nameRaw.(string); ok {
		name = s
	}
	if err := ValidateDataName(name); err != nil {
		return nil, err
	}

	valRaw, _ := hasAnyKey(spec, "value", "data_value", "dataValue")
	dataVal, err := EncodeDataValue(valRaw)
	if err != nil {
		return nil, err
	}

	return &xdr.ManageDataOp{
		DataName:  xdr.String64(name),
		DataValue: dataVal,
	}, nil
}

func buildManageSellOfferOp(spec map[string]any) (*xdr.ManageSellOfferOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil manage_sell_offer spec", ErrInvalidTxSpec)
	}
	selling, err := CoerceAsset(spec["selling"])
	if err != nil {
		return nil, fmt.Errorf("manage_sell_offer selling: %w", err)
	}
	buying, err := CoerceAsset(spec["buying"])
	if err != nil {
		return nil, fmt.Errorf("manage_sell_offer buying: %w", err)
	}
	amt, err := CoerceAmount(spec["amount"])
	if err != nil {
		return nil, fmt.Errorf("manage_sell_offer amount: %w", err)
	}
	if amt < 0 {
		return nil, fmt.Errorf("%w: manage_sell_offer amount %d must be non-negative", ErrInvalidTxSpec, amt)
	}
	price, err := ParsePriceFraction(spec["price"])
	if err != nil {
		return nil, fmt.Errorf("manage_sell_offer price: %w", err)
	}
	var offerID int64
	if rawID := firstPresent(spec, "offer_id", "offerId"); rawID != nil {
		id, err := CoerceInt64(rawID)
		if err != nil {
			return nil, fmt.Errorf("manage_sell_offer offer_id: %w", err)
		}
		if id < 0 {
			return nil, fmt.Errorf("%w: manage_sell_offer offer_id %d must be non-negative", ErrInvalidTxSpec, id)
		}
		offerID = id
	}
	return &xdr.ManageSellOfferOp{
		Selling: selling,
		Buying:  buying,
		Amount:  xdr.Int64(amt),
		Price:   price,
		OfferId: xdr.Int64(offerID),
	}, nil
}

func buildManageBuyOfferOp(spec map[string]any) (*xdr.ManageBuyOfferOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil manage_buy_offer spec", ErrInvalidTxSpec)
	}
	selling, err := CoerceAsset(spec["selling"])
	if err != nil {
		return nil, fmt.Errorf("manage_buy_offer selling: %w", err)
	}
	buying, err := CoerceAsset(spec["buying"])
	if err != nil {
		return nil, fmt.Errorf("manage_buy_offer buying: %w", err)
	}
	amtRaw := firstPresent(spec, "buy_amount", "buyAmount", "amount")
	buyAmt, err := CoerceAmount(amtRaw)
	if err != nil {
		return nil, fmt.Errorf("manage_buy_offer buy_amount: %w", err)
	}
	if buyAmt < 0 {
		return nil, fmt.Errorf("%w: manage_buy_offer buy_amount %d must be non-negative", ErrInvalidTxSpec, buyAmt)
	}
	price, err := ParsePriceFraction(spec["price"])
	if err != nil {
		return nil, fmt.Errorf("manage_buy_offer price: %w", err)
	}
	var offerID int64
	if rawID := firstPresent(spec, "offer_id", "offerId"); rawID != nil {
		id, err := CoerceInt64(rawID)
		if err != nil {
			return nil, fmt.Errorf("manage_buy_offer offer_id: %w", err)
		}
		if id < 0 {
			return nil, fmt.Errorf("%w: manage_buy_offer offer_id %d must be non-negative", ErrInvalidTxSpec, id)
		}
		offerID = id
	}
	return &xdr.ManageBuyOfferOp{
		Selling:   selling,
		Buying:    buying,
		BuyAmount: xdr.Int64(buyAmt),
		Price:     price,
		OfferId:   xdr.Int64(offerID),
	}, nil
}

func buildSetOptionsOp(spec map[string]any) (*xdr.SetOptionsOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil set_options spec", ErrInvalidTxSpec)
	}
	op := &xdr.SetOptionsOp{}

	if infRaw := firstPresent(spec, "inflation_dest", "inflationDest"); infRaw != nil {
		acc, err := CoerceAccountID(infRaw)
		if err != nil {
			return nil, fmt.Errorf("set_options inflation_dest: %w", err)
		}
		op.InflationDest = &acc
	}

	if cfRaw := firstPresent(spec, "clear_flags", "clearFlags"); cfRaw != nil {
		flags, err := ParseAccountFlags(cfRaw)
		if err != nil {
			return nil, fmt.Errorf("set_options clear_flags: %w", err)
		}
		op.ClearFlags = &flags
	}

	if sfRaw := firstPresent(spec, "set_flags", "setFlags"); sfRaw != nil {
		flags, err := ParseAccountFlags(sfRaw)
		if err != nil {
			return nil, fmt.Errorf("set_options set_flags: %w", err)
		}
		op.SetFlags = &flags
	}

	if mwRaw := firstPresent(spec, "master_weight", "masterWeight"); mwRaw != nil {
		w, err := ValidateThresholdWeight(mwRaw, "master_weight")
		if err != nil {
			return nil, err
		}
		op.MasterWeight = &w
	}

	if lwRaw := firstPresent(spec, "low_threshold", "lowThreshold"); lwRaw != nil {
		w, err := ValidateThresholdWeight(lwRaw, "low_threshold")
		if err != nil {
			return nil, err
		}
		op.LowThreshold = &w
	}

	if mtRaw := firstPresent(spec, "med_threshold", "medThreshold"); mtRaw != nil {
		w, err := ValidateThresholdWeight(mtRaw, "med_threshold")
		if err != nil {
			return nil, err
		}
		op.MedThreshold = &w
	}

	if htRaw := firstPresent(spec, "high_threshold", "highThreshold"); htRaw != nil {
		w, err := ValidateThresholdWeight(htRaw, "high_threshold")
		if err != nil {
			return nil, err
		}
		op.HighThreshold = &w
	}

	if hdRaw, ok := hasAnyKey(spec, "home_domain", "homeDomain"); ok && hdRaw != nil {
		hd, err := CoerceString(hdRaw)
		if err != nil {
			return nil, fmt.Errorf("set_options home_domain: %w", err)
		}
		if len(hd) > 32 {
			return nil, fmt.Errorf("%w: home_domain exceeds 32 bytes (%d)", ErrInvalidTxSpec, len(hd))
		}
		s32 := xdr.String32(hd)
		op.HomeDomain = &s32
	}

	if sigRaw, ok := spec["signer"]; ok && sigRaw != nil {
		signer, err := ParseSigner(sigRaw)
		if err != nil {
			return nil, err
		}
		op.Signer = signer
	}

	return op, nil
}

func buildChangeTrustOp(spec map[string]any) (*xdr.ChangeTrustOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil change_trust spec", ErrInvalidTxSpec)
	}
	lineVal := firstPresent(spec, "line", "asset")
	if lineVal == nil {
		return nil, fmt.Errorf("%w: change_trust requires 'line' or 'asset'", ErrInvalidTxSpec)
	}
	cta, err := CoerceChangeTrustAsset(lineVal)
	if err != nil {
		return nil, fmt.Errorf("change_trust line: %w", err)
	}
	limit := xdr.Int64(math.MaxInt64)
	if limVal, ok := spec["limit"]; ok && limVal != nil {
		lim, err := CoerceAmount(limVal)
		if err != nil {
			return nil, fmt.Errorf("change_trust limit: %w", err)
		}
		if lim < 0 {
			return nil, fmt.Errorf("%w: change_trust limit %d must be non-negative", ErrInvalidTxSpec, lim)
		}
		limit = xdr.Int64(lim)
	}
	return &xdr.ChangeTrustOp{
		Line:  cta,
		Limit: limit,
	}, nil
}

func buildPathPaymentStrictReceiveOp(spec map[string]any) (*xdr.PathPaymentStrictReceiveOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil path_payment_strict_receive spec", ErrInvalidTxSpec)
	}
	sendAsset, err := CoerceAsset(spec["send_asset"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_receive send_asset: %w", err)
	}
	sendMax, err := CoerceAmount(spec["send_max"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_receive send_max: %w", err)
	}
	if sendMax <= 0 {
		return nil, fmt.Errorf("%w: path_payment_strict_receive send_max must be positive", ErrInvalidTxSpec)
	}
	dest, err := CoerceMuxedAccount(spec["destination"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_receive destination: %w", err)
	}
	destAsset, err := CoerceAsset(spec["dest_asset"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_receive dest_asset: %w", err)
	}
	destAmount, err := CoerceAmount(spec["dest_amount"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_receive dest_amount: %w", err)
	}
	if destAmount <= 0 {
		return nil, fmt.Errorf("%w: path_payment_strict_receive dest_amount must be positive", ErrInvalidTxSpec)
	}
	path, err := coerceAssetPath(spec["path"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_receive path: %w", err)
	}
	return &xdr.PathPaymentStrictReceiveOp{
		SendAsset:   sendAsset,
		SendMax:     xdr.Int64(sendMax),
		Destination: dest,
		DestAsset:   destAsset,
		DestAmount:  xdr.Int64(destAmount),
		Path:        path,
	}, nil
}

func buildPathPaymentStrictSendOp(spec map[string]any) (*xdr.PathPaymentStrictSendOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil path_payment_strict_send spec", ErrInvalidTxSpec)
	}
	sendAsset, err := CoerceAsset(spec["send_asset"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_send send_asset: %w", err)
	}
	sendAmount, err := CoerceAmount(spec["send_amount"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_send send_amount: %w", err)
	}
	if sendAmount <= 0 {
		return nil, fmt.Errorf("%w: path_payment_strict_send send_amount must be positive", ErrInvalidTxSpec)
	}
	dest, err := CoerceMuxedAccount(spec["destination"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_send destination: %w", err)
	}
	destAsset, err := CoerceAsset(spec["dest_asset"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_send dest_asset: %w", err)
	}
	destMin, err := CoerceAmount(spec["dest_min"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_send dest_min: %w", err)
	}
	if destMin <= 0 {
		return nil, fmt.Errorf("%w: path_payment_strict_send dest_min must be positive", ErrInvalidTxSpec)
	}
	path, err := coerceAssetPath(spec["path"])
	if err != nil {
		return nil, fmt.Errorf("path_payment_strict_send path: %w", err)
	}
	return &xdr.PathPaymentStrictSendOp{
		SendAsset:   sendAsset,
		SendAmount:  xdr.Int64(sendAmount),
		Destination: dest,
		DestAsset:   destAsset,
		DestMin:     xdr.Int64(destMin),
		Path:        path,
	}, nil
}

func coerceAssetPath(raw any) ([]xdr.Asset, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case []xdr.Asset:
		if len(v) > 5 {
			return nil, fmt.Errorf("%w: path has %d assets, maximum is 5", ErrInvalidTxSpec, len(v))
		}
		return v, nil
	case []any:
		if len(v) > 5 {
			return nil, fmt.Errorf("%w: path has %d assets, maximum is 5", ErrInvalidTxSpec, len(v))
		}
		out := make([]xdr.Asset, len(v))
		for i, item := range v {
			asset, err := CoerceAsset(item)
			if err != nil {
				return nil, fmt.Errorf("path[%d]: %w", i, err)
			}
			out[i] = asset
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%w: unsupported path type %T", ErrInvalidTxSpec, raw)
	}
}

func buildCreatePassiveSellOfferOp(spec map[string]any) (*xdr.CreatePassiveSellOfferOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil create_passive_sell_offer spec", ErrInvalidTxSpec)
	}
	selling, err := CoerceAsset(spec["selling"])
	if err != nil {
		return nil, fmt.Errorf("create_passive_sell_offer selling: %w", err)
	}
	buying, err := CoerceAsset(spec["buying"])
	if err != nil {
		return nil, fmt.Errorf("create_passive_sell_offer buying: %w", err)
	}
	amt, err := CoerceAmount(spec["amount"])
	if err != nil {
		return nil, fmt.Errorf("create_passive_sell_offer amount: %w", err)
	}
	if amt <= 0 {
		return nil, fmt.Errorf("%w: create_passive_sell_offer amount must be positive", ErrInvalidTxSpec)
	}
	price, err := ParsePriceFraction(spec["price"])
	if err != nil {
		return nil, fmt.Errorf("create_passive_sell_offer price: %w", err)
	}
	return &xdr.CreatePassiveSellOfferOp{
		Selling: selling,
		Buying:  buying,
		Amount:  xdr.Int64(amt),
		Price:   price,
	}, nil
}

func buildAllowTrustOp(spec map[string]any) (*xdr.AllowTrustOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil allow_trust spec", ErrInvalidTxSpec)
	}
	trustor, err := CoerceAccountID(spec["trustor"])
	if err != nil {
		return nil, fmt.Errorf("allow_trust trustor: %w", err)
	}
	assetCode, err := buildAllowTrustAssetCode(spec["asset"])
	if err != nil {
		return nil, fmt.Errorf("allow_trust asset: %w", err)
	}
	authorize, err := parseAllowTrustAuthorize(spec["authorize"])
	if err != nil {
		return nil, fmt.Errorf("allow_trust authorize: %w", err)
	}
	return &xdr.AllowTrustOp{
		Trustor:   trustor,
		Asset:     assetCode,
		Authorize: authorize,
	}, nil
}

func buildAllowTrustAssetCode(raw any) (xdr.AssetCode, error) {
	var code string
	switch v := raw.(type) {
	case string:
		code = strings.TrimSpace(v)
		if i := strings.IndexByte(code, ':'); i >= 0 {
			code = strings.TrimSpace(code[:i])
		}
	case map[string]any:
		if c, ok := v["code"]; ok {
			s, err := CoerceString(c)
			if err != nil {
				return xdr.AssetCode{}, err
			}
			code = strings.TrimSpace(s)
		}
	default:
		return xdr.AssetCode{}, fmt.Errorf("%w: unsupported asset code type %T", ErrInvalidTxSpec, raw)
	}
	if code == "" || strings.EqualFold(code, "native") || strings.EqualFold(code, "xlm") {
		return xdr.AssetCode{}, fmt.Errorf("%w: allow_trust requires a credit asset code", ErrInvalidTxSpec)
	}
	if len(code) <= 4 {
		var c [4]byte
		copy(c[:], code)
		ac := xdr.AssetCode4(c)
		return xdr.AssetCode{Type: xdr.AssetTypeAssetTypeCreditAlphanum4, AssetCode4: &ac}, nil
	}
	if len(code) <= 12 {
		var c [12]byte
		copy(c[:], code)
		ac := xdr.AssetCode12(c)
		return xdr.AssetCode{Type: xdr.AssetTypeAssetTypeCreditAlphanum12, AssetCode12: &ac}, nil
	}
	return xdr.AssetCode{}, fmt.Errorf("%w: asset code %q exceeds 12 characters", ErrInvalidTxSpec, code)
}

func parseAllowTrustAuthorize(raw any) (xdr.Uint32, error) {
	if raw == nil {
		return 0, fmt.Errorf("%w: allow_trust requires 'authorize'", ErrInvalidTxSpec)
	}
	switch v := raw.(type) {
	case bool:
		if v {
			return 1, nil
		}
		return 0, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "authorized", "full", "true":
			return 1, nil
		case "authorized_to_maintain_liabilities", "maintain_liabilities":
			return 2, nil
		case "unauthorized", "none", "revoke", "false":
			return 0, nil
		}
	}
	n, err := CoerceUint32(raw)
	if err != nil {
		return 0, err
	}
	if n > 2 {
		return 0, fmt.Errorf("%w: allow_trust authorize must be 0, 1 or 2", ErrInvalidTxSpec)
	}
	return xdr.Uint32(n), nil
}

func buildClaimClaimableBalanceOp(balanceID any) (*xdr.ClaimClaimableBalanceOp, error) {
	id, err := parseClaimableBalanceIdentifier(balanceID)
	if err != nil {
		return nil, err
	}
	return &xdr.ClaimClaimableBalanceOp{BalanceId: id}, nil
}

func buildClawbackClaimableBalanceOp(balanceID any) (*xdr.ClawbackClaimableBalanceOp, error) {
	id, err := parseClaimableBalanceIdentifier(balanceID)
	if err != nil {
		return nil, err
	}
	return &xdr.ClawbackClaimableBalanceOp{BalanceId: id}, nil
}

func parseClaimableBalanceIdentifier(raw any) (xdr.ClaimableBalanceId, error) {
	if raw == nil {
		return xdr.ClaimableBalanceId{}, fmt.Errorf("%w: balance_id is required", ErrInvalidTxSpec)
	}
	switch v := raw.(type) {
	case xdr.ClaimableBalanceId:
		return v, nil
	case *xdr.ClaimableBalanceId:
		if v == nil {
			return xdr.ClaimableBalanceId{}, fmt.Errorf("%w: nil balance_id", ErrInvalidTxSpec)
		}
		return *v, nil
	case map[string]any:
		var id xdr.ClaimableBalanceId
		if err := encodeJSONInto(reflect.ValueOf(&id).Elem(), v, "balance_id"); err != nil {
			return xdr.ClaimableBalanceId{}, err
		}
		return id, nil
	default:
		id, err := parseClaimableBalanceIDInput(raw)
		if err != nil {
			return xdr.ClaimableBalanceId{}, err
		}
		return id, nil
	}
}

func buildRevokeSponsorshipOp(ledgerKeyRaw, signerRaw any) (*xdr.RevokeSponsorshipOp, error) {
	if ledgerKeyRaw != nil {
		key, err := parseLedgerKeyInput(ledgerKeyRaw)
		if err != nil {
			return nil, fmt.Errorf("ledger_key: %w", err)
		}
		return &xdr.RevokeSponsorshipOp{
			Type:      xdr.RevokeSponsorshipTypeRevokeSponsorshipLedgerEntry,
			LedgerKey: &key,
		}, nil
	}
	if signerRaw != nil {
		spec, ok := signerRaw.(map[string]any)
		if !ok {
			if s, ok := signerRaw.(*xdr.RevokeSponsorshipOpSigner); ok && s != nil {
				return &xdr.RevokeSponsorshipOp{
					Type:   xdr.RevokeSponsorshipTypeRevokeSponsorshipSigner,
					Signer: s,
				}, nil
			}
			return nil, fmt.Errorf("%w: signer must be an object with account_id and signer_key", ErrInvalidTxSpec)
		}
		accountRaw := firstPresent(spec, "account_id", "accountId", "account", "AccountId")
		if accountRaw == nil {
			return nil, fmt.Errorf("%w: signer requires 'account_id'", ErrInvalidTxSpec)
		}
		account, err := CoerceAccountID(accountRaw)
		if err != nil {
			return nil, fmt.Errorf("signer account_id: %w", err)
		}
		keyRaw := firstPresent(spec, "signer_key", "signerKey", "key", "SignerKey")
		if keyRaw == nil {
			return nil, fmt.Errorf("%w: signer requires 'signer_key'", ErrInvalidTxSpec)
		}
		key, err := ParseSignerKey(keyRaw)
		if err != nil {
			return nil, fmt.Errorf("signer signer_key: %w", err)
		}
		return &xdr.RevokeSponsorshipOp{
			Type: xdr.RevokeSponsorshipTypeRevokeSponsorshipSigner,
			Signer: &xdr.RevokeSponsorshipOpSigner{
				AccountId: account,
				SignerKey: key,
			},
		}, nil
	}
	return nil, fmt.Errorf("%w: revoke_sponsorship requires 'ledger_key' or 'signer'", ErrInvalidTxSpec)
}

func parseLedgerKeyInput(raw any) (xdr.LedgerKey, error) {
	var key xdr.LedgerKey
	switch v := raw.(type) {
	case xdr.LedgerKey:
		return v, nil
	case *xdr.LedgerKey:
		if v == nil {
			return key, fmt.Errorf("%w: nil ledger_key", ErrInvalidTxSpec)
		}
		return *v, nil
	case map[string]any:
		if err := encodeJSONInto(reflect.ValueOf(&key).Elem(), v, "ledger_key"); err != nil {
			return key, err
		}
		return key, nil
	case string:
		text := strings.TrimSpace(v)
		if b, err := base64.StdEncoding.DecodeString(text); err == nil {
			if err := key.UnmarshalBinary(b); err == nil {
				return key, nil
			}
		}
		if b, err := CoerceBytes(text); err == nil {
			if err := key.UnmarshalBinary(b); err == nil {
				return key, nil
			}
		}
		return key, fmt.Errorf("%w: ledger_key string is not a valid base64 or hex LedgerKey", ErrInvalidTxSpec)
	default:
		return key, fmt.Errorf("%w: unsupported ledger_key type %T", ErrInvalidTxSpec, raw)
	}
}

func buildSetTrustLineFlagsOp(spec map[string]any) (*xdr.SetTrustLineFlagsOp, error) {
	if spec == nil {
		return nil, fmt.Errorf("%w: nil set_trust_line_flags spec", ErrInvalidTxSpec)
	}
	trustor, err := CoerceAccountID(spec["trustor"])
	if err != nil {
		return nil, fmt.Errorf("set_trust_line_flags trustor: %w", err)
	}
	asset, err := CoerceAsset(spec["asset"])
	if err != nil {
		return nil, fmt.Errorf("set_trust_line_flags asset: %w", err)
	}
	if asset.Type == xdr.AssetTypeAssetTypeNative {
		return nil, fmt.Errorf("%w: set_trust_line_flags requires a credit asset", ErrInvalidTxSpec)
	}
	var clearFlags, setFlags xdr.Uint32
	if raw := spec["clear_flags"]; raw != nil {
		clearFlags, err = ParseTrustLineFlags(raw)
		if err != nil {
			return nil, fmt.Errorf("set_trust_line_flags clear_flags: %w", err)
		}
	}
	if raw := spec["set_flags"]; raw != nil {
		setFlags, err = ParseTrustLineFlags(raw)
		if err != nil {
			return nil, fmt.Errorf("set_trust_line_flags set_flags: %w", err)
		}
	}
	if spec["clear_flags"] == nil && spec["set_flags"] == nil {
		return nil, fmt.Errorf("%w: set_trust_line_flags requires 'set_flags' or 'clear_flags'", ErrInvalidTxSpec)
	}
	return &xdr.SetTrustLineFlagsOp{
		Trustor:    trustor,
		Asset:      asset,
		ClearFlags: clearFlags,
		SetFlags:   setFlags,
	}, nil
}

// ParseTrustLineFlags parses a trustline flag specification: an integer mask,
// a single flag name, or a list of flag names.
func ParseTrustLineFlags(v any) (xdr.Uint32, error) {
	if v == nil {
		return 0, fmt.Errorf("%w: trustline flags cannot be nil", ErrInvalidTxSpec)
	}
	switch val := v.(type) {
	case string:
		return parseSingleTrustLineFlag(val)
	case []string:
		var mask uint32
		for _, item := range val {
			f, err := parseSingleTrustLineFlag(item)
			if err != nil {
				return 0, err
			}
			mask |= uint32(f)
		}
		return xdr.Uint32(mask), nil
	case []any:
		var mask uint32
		for _, item := range val {
			f, err := ParseTrustLineFlags(item)
			if err != nil {
				return 0, err
			}
			mask |= uint32(f)
		}
		return xdr.Uint32(mask), nil
	default:
		u, err := CoerceUint32(v)
		if err != nil {
			return 0, fmt.Errorf("%w: trustline flags: %w", ErrInvalidTxSpec, err)
		}
		if u > 7 {
			return 0, fmt.Errorf("%w: trustline flags %d contain unknown bits", ErrInvalidTxSpec, u)
		}
		return xdr.Uint32(u), nil
	}
}

func parseSingleTrustLineFlag(s string) (xdr.Uint32, error) {
	trimmed := strings.ToLower(strings.TrimSpace(s))
	switch trimmed {
	case "authorized", "authorized_flag", "auth":
		return xdr.Uint32(xdr.TrustLineFlagsAuthorizedFlag), nil
	case "authorized_to_maintain_liabilities", "authorized_to_maintain_liabilities_flag", "maintain_liabilities":
		return xdr.Uint32(xdr.TrustLineFlagsAuthorizedToMaintainLiabilitiesFlag), nil
	case "trustline_clawback_enabled", "trustline_clawback_enabled_flag", "clawback_enabled":
		return xdr.Uint32(xdr.TrustLineFlagsTrustlineClawbackEnabledFlag), nil
	default:
		u, err := CoerceUint32(trimmed)
		if err != nil {
			return 0, fmt.Errorf("%w: unknown trustline flag %q", ErrInvalidTxSpec, s)
		}
		if u > 7 {
			return 0, fmt.Errorf("%w: trustline flags %d contain unknown bits", ErrInvalidTxSpec, u)
		}
		return xdr.Uint32(u), nil
	}
}

func normalizeOperationMap(m map[string]any) map[string]any {
	aliases := OperationSpecSchema().Aliases
	out := make(map[string]any, len(m))
	for k, v := range m {
		target := k
		if mapped, ok := aliases[k]; ok {
			target = mapped
		}
		if _, exists := out[target]; !exists || v != nil {
			out[target] = v
		}
	}
	return out
}
