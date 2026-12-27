package lens

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// CalculateNetBalanceDeltas is a convenience wrapper around
// DiffTransactionMetaBalances that returns the slice of BalanceDelta values
// directly, omitting entries where the balance did not change.
func calculateNetBalanceDeltas(meta *xdr.TransactionMeta) ([]BalanceDelta, error) {
	result, err := DiffTransactionMetaBalances(meta)
	if err != nil {
		return nil, err
	}
	return result.Changes, nil
}

// BatchDiffSummary summarises the aggregate differences between two
// LedgerCloseMetaBatch values.
type batchDiffSummary struct {
	LeftStartSequence  uint32 `json:"leftStartSequence"`
	LeftEndSequence    uint32 `json:"leftEndSequence"`
	RightStartSequence uint32 `json:"rightStartSequence"`
	RightEndSequence   uint32 `json:"rightEndSequence"`
	// LeftLedgerCount is the number of LedgerCloseMeta records in the left batch.
	LeftLedgerCount int `json:"leftLedgerCount"`
	// RightLedgerCount is the number of LedgerCloseMeta records in the right batch.
	RightLedgerCount int `json:"rightLedgerCount"`
	// LedgerCountDelta is RightLedgerCount - LeftLedgerCount.
	LedgerCountDelta int `json:"ledgerCountDelta"`
	// LeftTxCount is the total transaction count across all ledgers in the left batch.
	LeftTxCount int `json:"leftTxCount"`
	// RightTxCount is the total transaction count across all ledgers in the right batch.
	RightTxCount int `json:"rightTxCount"`
	// TxCountDelta is RightTxCount - LeftTxCount.
	TxCountDelta int `json:"txCountDelta"`
	// LeftFailedTxCount is the number of failed transactions in the left batch.
	LeftFailedTxCount int `json:"leftFailedTxCount"`
	// RightFailedTxCount is the number of failed transactions in the right batch.
	RightFailedTxCount int `json:"rightFailedTxCount"`
	// LeftFeeCharged is the total fee charged across all transactions in the left batch (stroops).
	LeftFeeCharged int64 `json:"leftFeeCharged"`
	// RightFeeCharged is the total fee charged across all transactions in the right batch (stroops).
	RightFeeCharged int64 `json:"rightFeeCharged"`
	// FeeChargedDelta is RightFeeCharged - LeftFeeCharged.
	FeeChargedDelta int64 `json:"feeChargedDelta"`
}

// DiffLedgerBatch computes aggregate statistics across two
// LedgerCloseMetaBatch values and returns a comparison summary. Either
// argument may be nil, in which case its statistics are recorded as zero.
func diffLedgerBatch(left, right *xdr.LedgerCloseMetaBatch) *batchDiffSummary {
	s := &batchDiffSummary{}
	if left != nil {
		s.LeftStartSequence = uint32(left.StartSequence)
		s.LeftEndSequence = uint32(left.EndSequence)
		s.LeftLedgerCount, s.LeftTxCount, s.LeftFailedTxCount, s.LeftFeeCharged = aggregateBatchStats(left)
	}
	if right != nil {
		s.RightStartSequence = uint32(right.StartSequence)
		s.RightEndSequence = uint32(right.EndSequence)
		s.RightLedgerCount, s.RightTxCount, s.RightFailedTxCount, s.RightFeeCharged = aggregateBatchStats(right)
	}
	s.LedgerCountDelta = s.RightLedgerCount - s.LeftLedgerCount
	s.TxCountDelta = s.RightTxCount - s.LeftTxCount
	s.FeeChargedDelta = s.RightFeeCharged - s.LeftFeeCharged
	return s
}

func aggregateBatchStats(batch *xdr.LedgerCloseMetaBatch) (ledgerCount, txCount, failedTxCount int, feeCharged int64) {
	if batch == nil {
		return
	}
	ledgerCount = len(batch.LedgerCloseMetas)
	for _, meta := range batch.LedgerCloseMetas {
		t, f, fee := ledgerCloseMetaTxStats(meta)
		txCount += t
		failedTxCount += f
		feeCharged += fee
	}
	return
}

func ledgerCloseMetaTxStats(meta xdr.LedgerCloseMeta) (txCount, failedTxCount int, feeCharged int64) {
	switch meta.V {
	case 0:
		if meta.V0 == nil {
			return
		}
		for _, tp := range meta.V0.TxProcessing {
			txCount++
			feeCharged += int64(tp.Result.Result.FeeCharged)
			if !tp.Result.Result.Successful() {
				failedTxCount++
			}
		}
	case 1:
		if meta.V1 == nil {
			return
		}
		for _, tp := range meta.V1.TxProcessing {
			txCount++
			feeCharged += int64(tp.Result.Result.FeeCharged)
			if !tp.Result.Result.Successful() {
				failedTxCount++
			}
		}
	case 2:
		if meta.V2 == nil {
			return
		}
		for _, tp := range meta.V2.TxProcessing {
			txCount++
			feeCharged += int64(tp.Result.Result.FeeCharged)
			if !tp.Result.Result.Successful() {
				failedTxCount++
			}
		}
	}
	return
}

// BalanceDelta describes the balance change for one ledger entry. Amounts are
// stored in stroops for XLM and in the asset's smallest ledger unit otherwise.
type BalanceDelta struct {
	EntryKey    string `json:"entryKey"`
	Holder      string `json:"holder"`
	Asset       string `json:"asset"`
	Before      int64  `json:"before"`
	After       int64  `json:"after"`
	Delta       int64  `json:"delta"`
	BeforeKnown bool   `json:"beforeKnown"`
	AfterKnown  bool   `json:"afterKnown"`
}

// MetaBalanceDiffResult contains deterministic balance changes extracted from
// transaction metadata.
type MetaBalanceDiffResult struct {
	SchemaVersion int            `json:"schemaVersion"`
	Changes       []BalanceDelta `json:"changes"`
}

// DiffTransactionMetaBalances derives account, trustline and claimable-balance
// deltas from a decoded TransactionMeta. No ledger or network lookups occur.
func DiffTransactionMetaBalances(meta *xdr.TransactionMeta) (*MetaBalanceDiffResult, error) {
	if meta == nil {
		return nil, fmt.Errorf("%w: nil transaction metadata", ErrInvalidArgument)
	}

	builders := make(map[string]*balanceDeltaBuilder)
	process := func(changes xdr.LedgerEntryChanges) error {
		for index := range changes {
			if err := applyLedgerEntryChange(builders, &changes[index]); err != nil {
				return fmt.Errorf("ledger change %d: %w", index, err)
			}
		}
		return nil
	}
	processOperations := func(operations []xdr.OperationMeta) error {
		for index := range operations {
			if err := process(operations[index].Changes); err != nil {
				return fmt.Errorf("operation metadata %d: %w", index, err)
			}
		}
		return nil
	}
	processOperationsV2 := func(operations []xdr.OperationMetaV2) error {
		for index := range operations {
			if err := process(operations[index].Changes); err != nil {
				return fmt.Errorf("operation metadata %d: %w", index, err)
			}
		}
		return nil
	}

	var err error
	switch meta.V {
	case 0:
		if meta.Operations == nil {
			return nil, fmt.Errorf("%w: transaction metadata v0 operations are missing", ErrInvalidArgument)
		}
		err = processOperations(*meta.Operations)
	case 1:
		if meta.V1 == nil {
			return nil, fmt.Errorf("%w: transaction metadata v1 arm is missing", ErrInvalidArgument)
		}
		if err = processOperations(meta.V1.Operations); err == nil {
			err = process(meta.V1.TxChanges)
		}
	case 2:
		if meta.V2 == nil {
			return nil, fmt.Errorf("%w: transaction metadata v2 arm is missing", ErrInvalidArgument)
		}
		if err = process(meta.V2.TxChangesBefore); err == nil {
			err = processOperations(meta.V2.Operations)
		}
		if err == nil {
			err = process(meta.V2.TxChangesAfter)
		}
	case 3:
		if meta.V3 == nil {
			return nil, fmt.Errorf("%w: transaction metadata v3 arm is missing", ErrInvalidArgument)
		}
		if err = process(meta.V3.TxChangesBefore); err == nil {
			err = processOperations(meta.V3.Operations)
		}
		if err == nil {
			err = process(meta.V3.TxChangesAfter)
		}
	case 4:
		if meta.V4 == nil {
			return nil, fmt.Errorf("%w: transaction metadata v4 arm is missing", ErrInvalidArgument)
		}
		if err = process(meta.V4.TxChangesBefore); err == nil {
			err = processOperationsV2(meta.V4.Operations)
		}
		if err == nil {
			err = process(meta.V4.TxChangesAfter)
		}
	default:
		return nil, fmt.Errorf("%w: TransactionMeta version %d", ErrUnsupportedType, meta.V)
	}
	if err != nil {
		return nil, err
	}

	result := &MetaBalanceDiffResult{SchemaVersion: 1, Changes: make([]BalanceDelta, 0, len(builders))}
	for _, builder := range builders {
		if !builder.afterKnown {
			continue
		}
		delta := BalanceDelta{
			EntryKey:    builder.entryKey,
			Holder:      builder.holder,
			Asset:       builder.asset,
			Before:      builder.before,
			After:       builder.after,
			BeforeKnown: builder.beforeKnown,
			AfterKnown:  true,
		}
		if delta.BeforeKnown {
			if (delta.Before < 0 && delta.After > math.MaxInt64+delta.Before) ||
				(delta.Before > 0 && delta.After < math.MinInt64+delta.Before) {
				return nil, fmt.Errorf("%w: balance delta overflows int64 for %s", ErrInvalidArgument, builder.entryKey)
			}
			delta.Delta = delta.After - delta.Before
		}
		if delta.BeforeKnown && delta.Delta == 0 {
			continue
		}
		result.Changes = append(result.Changes, delta)
	}
	sort.Slice(result.Changes, func(i, j int) bool {
		a, b := result.Changes[i], result.Changes[j]
		if a.Holder != b.Holder {
			return a.Holder < b.Holder
		}
		if a.Asset != b.Asset {
			return a.Asset < b.Asset
		}
		return a.EntryKey < b.EntryKey
	})
	return result, nil
}

type balanceDeltaBuilder struct {
	entryKey    string
	holder      string
	asset       string
	before      int64
	after       int64
	beforeKnown bool
	afterKnown  bool
}

type ledgerBalance struct {
	entryKey string
	holder   string
	asset    string
	amount   int64
}

func applyLedgerEntryChange(builders map[string]*balanceDeltaBuilder, change *xdr.LedgerEntryChange) error {
	if change == nil {
		return fmt.Errorf("%w: nil ledger entry change", ErrInvalidArgument)
	}
	var entry *xdr.LedgerEntry
	var removedKey *xdr.LedgerKey
	switch change.Type {
	case xdr.LedgerEntryChangeTypeLedgerEntryState:
		entry = change.State
	case xdr.LedgerEntryChangeTypeLedgerEntryCreated:
		entry = change.Created
	case xdr.LedgerEntryChangeTypeLedgerEntryUpdated:
		entry = change.Updated
	case xdr.LedgerEntryChangeTypeLedgerEntryRestored:
		entry = change.Restored
	case xdr.LedgerEntryChangeTypeLedgerEntryRemoved:
		removedKey = change.Removed
	default:
		return fmt.Errorf("%w: unknown ledger entry change type %d", ErrInvalidArgument, change.Type)
	}

	var keyID string
	var balance *ledgerBalance
	if entry != nil {
		point, tracked, err := balanceFromEntry(entry)
		if err != nil {
			return err
		}
		keyID = point.entryKey
		if tracked {
			balance = &point
		}
	} else if removedKey != nil {
		keyBytes, err := removedKey.MarshalBinary()
		if err != nil {
			return fmt.Errorf("encoding removed ledger key: %w", err)
		}
		keyID = hex.EncodeToString(keyBytes)
	} else {
		return fmt.Errorf("%w: change arm %s is missing", ErrInvalidArgument, change.Type)
	}

	builder := builders[keyID]
	if balance == nil && builder == nil {
		return nil
	}
	if balance != nil && builder == nil {
		builder = &balanceDeltaBuilder{entryKey: keyID, holder: balance.holder, asset: balance.asset}
		builders[keyID] = builder
	}
	if balance != nil && (builder.holder != balance.holder || builder.asset != balance.asset) {
		return fmt.Errorf("%w: ledger key changed balance identity", ErrInvalidArgument)
	}

	switch change.Type {
	case xdr.LedgerEntryChangeTypeLedgerEntryState:
		if balance == nil {
			return nil
		}
		if !builder.beforeKnown {
			builder.before = balance.amount
			builder.beforeKnown = true
		}
	case xdr.LedgerEntryChangeTypeLedgerEntryCreated:
		if balance == nil {
			return nil
		}
		if !builder.beforeKnown {
			builder.before = 0
			builder.beforeKnown = true
		}
		builder.after = balance.amount
		builder.afterKnown = true
	case xdr.LedgerEntryChangeTypeLedgerEntryUpdated, xdr.LedgerEntryChangeTypeLedgerEntryRestored:
		if balance == nil {
			return nil
		}
		builder.after = balance.amount
		builder.afterKnown = true
	case xdr.LedgerEntryChangeTypeLedgerEntryRemoved:
		builder.after = 0
		builder.afterKnown = true
	}
	return nil
}

func balanceFromEntry(entry *xdr.LedgerEntry) (ledgerBalance, bool, error) {
	if entry == nil {
		return ledgerBalance{}, false, fmt.Errorf("%w: nil ledger entry", ErrInvalidArgument)
	}
	key, err := safeLedgerKey(entry)
	if err != nil {
		return ledgerBalance{}, false, err
	}
	keyBytes, err := key.MarshalBinary()
	if err != nil {
		return ledgerBalance{}, false, fmt.Errorf("encoding ledger key: %w", err)
	}
	point := ledgerBalance{entryKey: hex.EncodeToString(keyBytes)}
	switch entry.Data.Type {
	case xdr.LedgerEntryTypeAccount:
		if entry.Data.Account == nil {
			return ledgerBalance{}, false, fmt.Errorf("%w: account ledger entry arm is missing", ErrInvalidArgument)
		}
		address, err := entry.Data.Account.AccountId.GetAddress()
		if err != nil {
			return ledgerBalance{}, false, fmt.Errorf("formatting account id: %w", err)
		}
		point.holder = address
		point.asset = "XLM"
		point.amount = int64(entry.Data.Account.Balance)
		return point, true, nil
	case xdr.LedgerEntryTypeTrustline:
		if entry.Data.TrustLine == nil {
			return ledgerBalance{}, false, fmt.Errorf("%w: trustline ledger entry arm is missing", ErrInvalidArgument)
		}
		address, err := entry.Data.TrustLine.AccountId.GetAddress()
		if err != nil {
			return ledgerBalance{}, false, fmt.Errorf("formatting trustline account id: %w", err)
		}
		asset, err := trustlineAssetName(entry.Data.TrustLine.Asset)
		if err != nil {
			return ledgerBalance{}, false, err
		}
		point.holder = address
		point.asset = asset
		point.amount = int64(entry.Data.TrustLine.Balance)
		return point, true, nil
	case xdr.LedgerEntryTypeClaimableBalance:
		if entry.Data.ClaimableBalance == nil {
			return ledgerBalance{}, false, fmt.Errorf("%w: claimable-balance ledger entry arm is missing", ErrInvalidArgument)
		}
		asset, err := classicAssetName(entry.Data.ClaimableBalance.Asset)
		if err != nil {
			return ledgerBalance{}, false, err
		}
		point.holder = "claimable-balance:" + point.entryKey
		point.asset = asset
		point.amount = int64(entry.Data.ClaimableBalance.Amount)
		return point, true, nil
	default:
		return point, false, nil
	}
}

func safeLedgerKey(entry *xdr.LedgerEntry) (key xdr.LedgerKey, err error) {
	defer func() {
		if recover() != nil {
			key = xdr.LedgerKey{}
			err = fmt.Errorf("%w: malformed ledger entry key", ErrInvalidArgument)
		}
	}()
	key, err = entry.LedgerKey()
	if err != nil {
		return xdr.LedgerKey{}, fmt.Errorf("deriving ledger key: %w", err)
	}
	return key, nil
}

func trustlineAssetName(asset xdr.TrustLineAsset) (string, error) {
	switch asset.Type {
	case xdr.AssetTypeAssetTypeNative:
		return "XLM", nil
	case xdr.AssetTypeAssetTypeCreditAlphanum4:
		if asset.AlphaNum4 == nil {
			break
		}
		return asset.ToAsset().StringCanonical(), nil
	case xdr.AssetTypeAssetTypeCreditAlphanum12:
		if asset.AlphaNum12 == nil {
			break
		}
		return asset.ToAsset().StringCanonical(), nil
	case xdr.AssetTypeAssetTypePoolShare:
		if asset.LiquidityPoolId == nil {
			break
		}
		return "pool:" + hex.EncodeToString(asset.LiquidityPoolId[:]), nil
	}
	return "", fmt.Errorf("%w: malformed trustline asset", ErrInvalidArgument)
}

func classicAssetName(asset xdr.Asset) (string, error) {
	switch asset.Type {
	case xdr.AssetTypeAssetTypeNative:
		return "XLM", nil
	case xdr.AssetTypeAssetTypeCreditAlphanum4:
		if asset.AlphaNum4 == nil {
			return "", fmt.Errorf("%w: malformed classic asset", ErrInvalidArgument)
		}
		return asset.StringCanonical(), nil
	case xdr.AssetTypeAssetTypeCreditAlphanum12:
		if asset.AlphaNum12 == nil {
			return "", fmt.Errorf("%w: malformed classic asset", ErrInvalidArgument)
		}
		return asset.StringCanonical(), nil
	default:
		return "", fmt.Errorf("%w: malformed classic asset", ErrInvalidArgument)
	}
}

// RecordStats is the one-line summary of a single XDR record. FeeCharged and
// SorobanInstructions are nil when the record carries no such information.
type RecordStats struct {
	Type                string  `json:"type"`
	Bytes               int     `json:"bytes"`
	TxCount             int     `json:"txCount"`
	OpCount             int     `json:"opCount"`
	FailedTxCount       int     `json:"failedTxCount"`
	FeeCharged          *int64  `json:"feeCharged"`
	SorobanInstructions *uint64 `json:"sorobanInstructions"`
}

// inspectTypes are tried in order when no type is given.
var inspectTypes = []string{
	"TransactionEnvelope", "LedgerCloseMetaBatch", "LedgerCloseMeta",
	"TransactionResultPair", "TransactionResult",
}

// Add accumulates other into s.
func (s *RecordStats) Add(other RecordStats) {
	s.Bytes += other.Bytes
	s.TxCount += other.TxCount
	s.OpCount += other.OpCount
	s.FailedTxCount += other.FailedTxCount
	if other.FeeCharged != nil {
		s.addFee(*other.FeeCharged)
	}
	if other.SorobanInstructions != nil {
		s.addInstructions(*other.SorobanInstructions)
	}
}

func (s *RecordStats) addFee(fee int64) {
	if s.FeeCharged == nil {
		s.FeeCharged = new(int64)
	}
	*s.FeeCharged += fee
}

func (s *RecordStats) addInstructions(n uint64) {
	if s.SorobanInstructions == nil {
		s.SorobanInstructions = new(uint64)
	}
	*s.SorobanInstructions += n
}

func (s *RecordStats) addEnvelope(env xdr.TransactionEnvelope) {
	s.OpCount += len(env.Operations())
	tx := env.V1
	if env.FeeBump != nil {
		tx = env.FeeBump.Tx.InnerTx.V1
	}
	if tx != nil && tx.Tx.Ext.SorobanData != nil {
		s.addInstructions(uint64(tx.Tx.Ext.SorobanData.Resources.Instructions))
	}
}

func (s *RecordStats) addLedger(meta xdr.LedgerCloseMeta) {
	txs, failed, fee := ledgerCloseMetaTxStats(meta)
	s.TxCount += txs
	s.FailedTxCount += failed
	s.addFee(fee)
	for _, env := range meta.TransactionEnvelopes() {
		s.addEnvelope(env)
	}
}

func (s *RecordStats) addResult(result xdr.TransactionResult) {
	s.TxCount++
	s.addFee(int64(result.FeeCharged))
	if !result.Successful() {
		s.FailedTxCount++
	}
}

// InspectXDR summarizes a binary XDR record without building a Node tree. A
// LedgerCloseMetaBatch yields one entry per ledger (or one for the batch when it
// is empty); every other record yields exactly one. An empty typeName tries the types that carry transaction metrics, then falls
// back to the registry, reporting only the type and size.
func InspectXDR(raw []byte, typeName string) ([]RecordStats, error) {
	payload := base64.StdEncoding.EncodeToString(raw)
	candidates := inspectTypes
	if typeName != "" {
		candidates = []string{typeName}
	}
	for _, name := range candidates {
		var dest any
		switch {
		case strings.EqualFold(name, "TransactionEnvelope"):
			dest = new(xdr.TransactionEnvelope)
		case strings.EqualFold(name, "LedgerCloseMetaBatch"):
			dest = new(xdr.LedgerCloseMetaBatch)
		case strings.EqualFold(name, "LedgerCloseMeta"):
			dest = new(xdr.LedgerCloseMeta)
		case strings.EqualFold(name, "TransactionResultPair"):
			dest = new(xdr.TransactionResultPair)
		case strings.EqualFold(name, "TransactionResult"):
			dest = new(xdr.TransactionResult)
		default:
			continue
		}
		if err := unmarshalXDR(raw, dest, name); err != nil {
			if typeName != "" {
				return nil, err
			}
			continue
		}
		stats := RecordStats{Bytes: len(raw)}
		switch v := dest.(type) {
		case *xdr.TransactionEnvelope:
			stats.Type, stats.TxCount = "TransactionEnvelope", 1
			stats.addEnvelope(*v)
		case *xdr.LedgerCloseMetaBatch:
			if len(v.LedgerCloseMetas) == 0 {
				stats.Type = "LedgerCloseMetaBatch"
				break
			}
			ledgers := make([]RecordStats, len(v.LedgerCloseMetas))
			for i, meta := range v.LedgerCloseMetas {
				encoded, err := meta.MarshalBinary()
				if err != nil {
					return nil, fmt.Errorf("encoding ledger %d: %w", i, err)
				}
				ledgers[i] = RecordStats{Type: "LedgerCloseMeta", Bytes: len(encoded)}
				ledgers[i].addLedger(meta)
			}
			return ledgers, nil
		case *xdr.LedgerCloseMeta:
			stats.Type = "LedgerCloseMeta"
			stats.addLedger(*v)
		case *xdr.TransactionResultPair:
			stats.Type = "TransactionResultPair"
			stats.addResult(v.Result)
		case *xdr.TransactionResult:
			stats.Type = "TransactionResult"
			stats.addResult(*v)
		}
		return []RecordStats{stats}, nil
	}
	result, err := Validate(payload, typeName)
	if err != nil {
		return nil, err
	}
	return []RecordStats{{Type: result.Type, Bytes: result.Bytes}}, nil
}
