package lens

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/stellar/go-stellar-sdk/amount"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// LedgerEntryEffectKind is what an operation did to one ledger entry.
type LedgerEntryEffectKind string

const (
	// EffectCreated marks a ledger entry the operation added.
	EffectCreated LedgerEntryEffectKind = "CREATED"
	// EffectUpdated marks a ledger entry the operation changed.
	EffectUpdated LedgerEntryEffectKind = "UPDATED"
	// EffectRemoved marks a ledger entry the operation deleted.
	EffectRemoved LedgerEntryEffectKind = "REMOVED"
	// EffectRestored marks an archived ledger entry the operation restored.
	EffectRestored LedgerEntryEffectKind = "RESTORED"
)

// LedgerFieldChange is one field of a ledger entry that an operation changed.
//
// Amounts are formatted in their ledger unit and repeat the raw stroop
// difference in Delta, which is what makes a payment legible without mental
// arithmetic.
type LedgerFieldChange struct {
	// Field is the XDR field name, e.g. "Balance".
	Field string `json:"field"`
	// Before is the field's previous rendering; empty when the entry is new.
	Before string `json:"before,omitempty"`
	// After is the field's new rendering; empty when the field was cleared.
	After string `json:"after,omitempty"`
	// Delta is the signed change for amount fields, e.g. "-100.0000000".
	Delta string `json:"delta,omitempty"`
	// Unit names the amount's asset, e.g. "XLM".
	Unit string `json:"unit,omitempty"`
}

// String renders the change as "before → after unit (delta)".
func (c LedgerFieldChange) String() string {
	unit := ""
	if c.Unit != "" {
		unit = " " + c.Unit
	}
	switch {
	case c.Delta != "":
		return fmt.Sprintf("%s → %s%s (%s)", c.Before, c.After, unit, c.Delta)
	case c.Before != "":
		return fmt.Sprintf("%s → %s%s", c.Before, c.After, unit)
	default:
		return c.After + unit
	}
}

// LedgerEntryEffect records that one operation created, updated, removed or
// restored a ledger entry, with the fields that differ from the prior state.
type LedgerEntryEffect struct {
	// Kind is the operation's effect on the entry.
	Kind LedgerEntryEffectKind `json:"kind"`
	// EntryType is the XDR ledger-entry type, e.g. "AccountEntry".
	EntryType string `json:"entryType"`
	// Key identifies the entry, e.g. an account address or "G.../USDC:G...".
	Key string `json:"key"`
	// Role is "source" when the entry belongs to the operation's source account.
	Role string `json:"role,omitempty"`
	// Changes lists the fields that differ from the prior state. It is empty
	// for a removed entry, whose remaining fields no longer exist.
	Changes []LedgerFieldChange `json:"changes,omitempty"`

	// account is the strkey the entry belongs to, when it has one. It labels
	// the operation source and is not part of the serialized effect.
	account string
}

// OperationEffects lists the ledger entries one operation touched.
type OperationEffects struct {
	// Index is the operation's zero-based position in the transaction.
	Index int `json:"index"`
	// Entries lists the affected ledger entries in application order.
	Entries []LedgerEntryEffect `json:"entries,omitempty"`
}

// ExplainOperationEffects reads the per-operation ledger changes from
// transaction metadata. It supports every TransactionMeta version: v0 to v3
// carry OperationMeta, and v4 carries OperationMetaV2.
//
// The metadata is the definitive record of what a transaction changed: unlike
// the envelope, which says what was attempted, it says which entries were
// created, updated and deleted, and what their values were before and after.
func ExplainOperationEffects(meta *xdr.TransactionMeta) ([]OperationEffects, error) {
	if meta == nil {
		return nil, fmt.Errorf("%w: nil transaction metadata", ErrInvalidArgument)
	}
	changes, err := operationMetaChanges(meta)
	if err != nil {
		return nil, err
	}
	effects := make([]OperationEffects, len(changes))
	for i, perOperation := range changes {
		entries, err := effectsFromChanges(perOperation)
		if err != nil {
			return nil, fmt.Errorf("operation %d: %w", i, err)
		}
		effects[i] = OperationEffects{Index: i, Entries: entries}
	}
	return effects, nil
}

// AttachOperationEffects adds the ledger entries recorded in meta to the
// matching operations of s. Operations the metadata does not describe keep an
// empty effect list, which is the normal case for a failed transaction whose
// operations never applied.
func AttachOperationEffects(s *Summary, meta *Value) error {
	if s == nil {
		return fmt.Errorf("%w: nil summary", ErrInvalidArgument)
	}
	if meta == nil {
		return nil
	}
	m, ok := meta.Raw.(*xdr.TransactionMeta)
	if !ok {
		return fmt.Errorf("%w: expected *xdr.TransactionMeta, got %T", ErrInvalidArgument, meta.Raw)
	}
	effects, err := ExplainOperationEffects(m)
	if err != nil {
		return err
	}
	for _, perOperation := range effects {
		if perOperation.Index >= len(s.Operations) {
			break
		}
		op := &s.Operations[perOperation.Index]
		source := op.Source
		if source == "" {
			source = s.Source
		}
		for i := range perOperation.Entries {
			if source != "" && perOperation.Entries[i].account == source {
				perOperation.Entries[i].Role = "source"
			}
		}
		op.Effects = perOperation.Entries
	}
	return nil
}

// operationMetaChanges returns the ledger changes of each operation, flattening
// the version-specific TransactionMeta shapes.
func operationMetaChanges(meta *xdr.TransactionMeta) ([]xdr.LedgerEntryChanges, error) {
	switch meta.V {
	case 0:
		if meta.Operations == nil {
			return nil, fmt.Errorf("%w: transaction metadata v0 operations are missing", ErrInvalidArgument)
		}
		return operationChangesV0(*meta.Operations), nil
	case 1:
		if meta.V1 == nil {
			return nil, fmt.Errorf("%w: transaction metadata v1 arm is missing", ErrInvalidArgument)
		}
		return operationChangesV0(meta.V1.Operations), nil
	case 2:
		if meta.V2 == nil {
			return nil, fmt.Errorf("%w: transaction metadata v2 arm is missing", ErrInvalidArgument)
		}
		return operationChangesV0(meta.V2.Operations), nil
	case 3:
		if meta.V3 == nil {
			return nil, fmt.Errorf("%w: transaction metadata v3 arm is missing", ErrInvalidArgument)
		}
		return operationChangesV0(meta.V3.Operations), nil
	case 4:
		if meta.V4 == nil {
			return nil, fmt.Errorf("%w: transaction metadata v4 arm is missing", ErrInvalidArgument)
		}
		changes := make([]xdr.LedgerEntryChanges, len(meta.V4.Operations))
		for i, op := range meta.V4.Operations {
			changes[i] = op.Changes
		}
		return changes, nil
	default:
		return nil, fmt.Errorf("%w: TransactionMeta version %d", ErrUnsupportedType, meta.V)
	}
}

func operationChangesV0(operations []xdr.OperationMeta) []xdr.LedgerEntryChanges {
	changes := make([]xdr.LedgerEntryChanges, len(operations))
	for i, op := range operations {
		changes[i] = op.Changes
	}
	return changes
}

// effectsFromChanges turns one operation's LedgerEntryChanges into effects.
// The XDR sequence is state-then-result, so a preceding LEDGER_ENTRY_STATE is
// what an UPDATED or REMOVED change is compared against.
func effectsFromChanges(changes xdr.LedgerEntryChanges) ([]LedgerEntryEffect, error) {
	states := make(map[string]*xdr.LedgerEntry)
	effects := make([]LedgerEntryEffect, 0, len(changes))
	for i := range changes {
		change := &changes[i]
		switch change.Type {
		case xdr.LedgerEntryChangeTypeLedgerEntryState:
			if change.State == nil {
				return nil, fmt.Errorf("ledger change %d: %w: state arm is missing", i, ErrInvalidArgument)
			}
			key, err := entryIdentity(change.State)
			if err != nil {
				return nil, fmt.Errorf("ledger change %d: %w", i, err)
			}
			states[key] = change.State
		case xdr.LedgerEntryChangeTypeLedgerEntryCreated:
			effect, err := effectFromEntry(EffectCreated, change.Created, nil)
			if err != nil {
				return nil, fmt.Errorf("ledger change %d: %w", i, err)
			}
			effects = append(effects, effect)
			if key, err := entryIdentity(change.Created); err == nil {
				states[key] = change.Created
			}
		case xdr.LedgerEntryChangeTypeLedgerEntryUpdated:
			before, err := priorState(states, change.Updated)
			if err != nil {
				return nil, fmt.Errorf("ledger change %d: %w", i, err)
			}
			effect, err := effectFromEntry(EffectUpdated, change.Updated, before)
			if err != nil {
				return nil, fmt.Errorf("ledger change %d: %w", i, err)
			}
			effects = append(effects, effect)
		case xdr.LedgerEntryChangeTypeLedgerEntryRestored:
			before, err := priorState(states, change.Restored)
			if err != nil {
				return nil, fmt.Errorf("ledger change %d: %w", i, err)
			}
			effect, err := effectFromEntry(EffectRestored, change.Restored, before)
			if err != nil {
				return nil, fmt.Errorf("ledger change %d: %w", i, err)
			}
			effects = append(effects, effect)
		case xdr.LedgerEntryChangeTypeLedgerEntryRemoved:
			if change.Removed == nil {
				return nil, fmt.Errorf("ledger change %d: %w: removed arm is missing", i, ErrInvalidArgument)
			}
			entryType, key := describeLedgerKey(change.Removed)
			effects = append(effects, LedgerEntryEffect{Kind: EffectRemoved, EntryType: entryType, Key: key})
		default:
			return nil, fmt.Errorf("ledger change %d: %w: unknown ledger entry change type %d", i, ErrInvalidArgument, change.Type)
		}
	}
	return effects, nil
}

// priorState returns the state recorded for entry, and remembers entry as the
// state a later change of the same key should be compared against.
func priorState(states map[string]*xdr.LedgerEntry, entry *xdr.LedgerEntry) (*xdr.LedgerEntry, error) {
	key, err := entryIdentity(entry)
	if err != nil {
		return nil, err
	}
	before := states[key]
	states[key] = entry
	return before, nil
}

func effectFromEntry(kind LedgerEntryEffectKind, entry *xdr.LedgerEntry, before *xdr.LedgerEntry) (LedgerEntryEffect, error) {
	if entry == nil {
		return LedgerEntryEffect{}, fmt.Errorf("%w: %s change has no ledger entry", ErrInvalidArgument, kind)
	}
	entryType, key, account := describeLedgerEntry(entry)
	after := ledgerEntryFields(entry)
	effect := LedgerEntryEffect{Kind: kind, EntryType: entryType, Key: key, account: account}
	if before == nil {
		effect.Changes = initialFieldChanges(after)
		return effect, nil
	}
	effect.Changes = diffLedgerFields(ledgerEntryFields(before), after)
	return effect, nil
}

// entryIdentity returns a stable key for an entry so a state change and the
// update it describes can be paired.
func entryIdentity(entry *xdr.LedgerEntry) (string, error) {
	if entry == nil {
		return "", fmt.Errorf("%w: nil ledger entry", ErrInvalidArgument)
	}
	key, err := safeLedgerKey(entry)
	if err != nil {
		return "", err
	}
	raw, err := key.MarshalBinary()
	if err != nil {
		return "", fmt.Errorf("encoding ledger key: %w", err)
	}
	return string(raw), nil
}

// ledgerField is one displayable attribute of a ledger entry. Amounts keep the
// raw stroop value so a difference can be rendered as a signed delta.
type ledgerField struct {
	name     string
	value    string
	unit     string
	stroops  int64
	number   int64
	isAmount bool
	numeric  bool
	empty    bool
}

func textField(name, value string) ledgerField {
	return ledgerField{name: name, value: value, empty: value == ""}
}

func intField(name string, value int64) ledgerField {
	return ledgerField{
		name:    name,
		value:   strconv.FormatInt(value, 10),
		number:  value,
		numeric: true,
		empty:   value == 0,
	}
}

func amountField(name string, stroops int64, unit string) ledgerField {
	return ledgerField{
		name:     name,
		value:    amount.String(xdr.Int64(stroops)),
		unit:     unit,
		stroops:  stroops,
		number:   stroops,
		isAmount: true,
		numeric:  true,
		empty:    stroops == 0,
	}
}

// initialFieldChanges lists the fields of a newly created entry. Amounts are
// always listed, including a zero balance, because "opened at zero" is a fact
// about the entry; other zero-valued fields say nothing.
func initialFieldChanges(fields []ledgerField) []LedgerFieldChange {
	changes := make([]LedgerFieldChange, 0, len(fields))
	for _, field := range fields {
		if field.empty && !field.isAmount {
			continue
		}
		changes = append(changes, LedgerFieldChange{
			Field: field.name,
			After: field.value,
			Unit:  field.unit,
		})
	}
	return changes
}

// diffLedgerFields returns the fields that differ between before and after, in
// after's field order, followed by fields the after state no longer has.
func diffLedgerFields(before, after []ledgerField) []LedgerFieldChange {
	previous := make(map[string]ledgerField, len(before))
	for _, field := range before {
		previous[field.name] = field
	}
	var changes []LedgerFieldChange
	for _, field := range after {
		old, ok := previous[field.name]
		if !ok {
			changes = append(changes, LedgerFieldChange{Field: field.name, After: field.value, Unit: field.unit})
			continue
		}
		delete(previous, field.name)
		if field.isAmount && old.isAmount {
			if field.stroops == old.stroops {
				continue
			}
			changes = append(changes, LedgerFieldChange{
				Field:  field.name,
				Before: old.value,
				After:  field.value,
				Delta:  signedAmount(field.stroops - old.stroops),
				Unit:   field.unit,
			})
			continue
		}
		if field.numeric && old.numeric {
			if field.number == old.number {
				continue
			}
			changes = append(changes, LedgerFieldChange{
				Field:  field.name,
				Before: old.value,
				After:  field.value,
				Delta:  signedInt(field.number - old.number),
				Unit:   field.unit,
			})
			continue
		}
		if field.value == old.value {
			continue
		}
		changes = append(changes, LedgerFieldChange{
			Field:  field.name,
			Before: orNone(old.value),
			After:  orNone(field.value),
			Unit:   field.unit,
		})
	}
	for _, field := range before {
		if _, ok := previous[field.name]; !ok {
			continue
		}
		changes = append(changes, LedgerFieldChange{
			Field:  field.name,
			Before: orNone(field.value),
			After:  "(none)",
			Unit:   field.unit,
		})
	}
	return changes
}

// signedAmount renders a stroop difference with an explicit sign, because a
// ledger effect is only useful if the direction is unambiguous.
func signedAmount(stroops int64) string {
	if stroops > 0 {
		return "+" + amount.String(xdr.Int64(stroops))
	}
	return amount.String(xdr.Int64(stroops))
}

// signedInt renders a count difference, e.g. "+1" for one more subentry.
func signedInt(value int64) string {
	if value > 0 {
		return "+" + strconv.FormatInt(value, 10)
	}
	return strconv.FormatInt(value, 10)
}

func orNone(value string) string {
	if value == "" {
		return "(none)"
	}
	return value
}

// ledgerEntryFields returns the fields worth showing for an entry. Amounts keep
// their asset as the unit; everything else is rendered as text.
func ledgerEntryFields(entry *xdr.LedgerEntry) []ledgerField {
	if entry == nil {
		return nil
	}
	switch entry.Data.Type {
	case xdr.LedgerEntryTypeAccount:
		account := entry.Data.Account
		if account == nil {
			return nil
		}
		fields := []ledgerField{
			amountField("Balance", int64(account.Balance), "XLM"),
			intField("SeqNum", int64(account.SeqNum)),
			intField("NumSubEntries", int64(account.NumSubEntries)),
			intField("Flags", int64(account.Flags)),
			textField("HomeDomain", string(account.HomeDomain)),
			intField("Signers", int64(len(account.Signers))),
		}
		if account.InflationDest != nil {
			if address, err := account.InflationDest.GetAddress(); err == nil {
				fields = append(fields, textField("InflationDest", address))
			}
		}
		return fields

	case xdr.LedgerEntryTypeTrustline:
		trustline := entry.Data.TrustLine
		if trustline == nil {
			return nil
		}
		unit := trustlineAssetCode(trustline.Asset)
		return []ledgerField{
			amountField("Balance", int64(trustline.Balance), unit),
			amountField("Limit", int64(trustline.Limit), unit),
			intField("Flags", int64(trustline.Flags)),
		}

	case xdr.LedgerEntryTypeOffer:
		offer := entry.Data.Offer
		if offer == nil {
			return nil
		}
		return []ledgerField{
			amountField("Amount", int64(offer.Amount), assetCode(offer.Selling)),
			textField("Price", fmt.Sprintf("%d/%d", offer.Price.N, offer.Price.D)),
			textField("Selling", offer.Selling.StringCanonical()),
			textField("Buying", offer.Buying.StringCanonical()),
			intField("Flags", int64(offer.Flags)),
		}

	case xdr.LedgerEntryTypeData:
		data := entry.Data.Data
		if data == nil {
			return nil
		}
		return []ledgerField{
			textField("DataName", string(data.DataName)),
			intField("ValueBytes", int64(len(data.DataValue))),
		}

	case xdr.LedgerEntryTypeClaimableBalance:
		balance := entry.Data.ClaimableBalance
		if balance == nil {
			return nil
		}
		return []ledgerField{
			amountField("Amount", int64(balance.Amount), assetCode(balance.Asset)),
			intField("Claimants", int64(len(balance.Claimants))),
		}

	case xdr.LedgerEntryTypeLiquidityPool:
		pool := entry.Data.LiquidityPool
		if pool == nil || pool.Body.ConstantProduct == nil {
			return nil
		}
		constant := pool.Body.ConstantProduct
		return []ledgerField{
			intField("TotalPoolShares", int64(constant.TotalPoolShares)),
			amountField("ReserveA", int64(constant.ReserveA), assetCode(constant.Params.AssetA)),
			amountField("ReserveB", int64(constant.ReserveB), assetCode(constant.Params.AssetB)),
		}

	case xdr.LedgerEntryTypeContractData:
		data := entry.Data.ContractData
		if data == nil {
			return nil
		}
		return []ledgerField{
			textField("Durability", strings.TrimPrefix(data.Durability.String(), "ContractDataDurability")),
			textField("ValueType", strings.TrimPrefix(data.Val.Type.String(), "ScValType")),
		}

	case xdr.LedgerEntryTypeContractCode:
		code := entry.Data.ContractCode
		if code == nil {
			return nil
		}
		return []ledgerField{intField("CodeBytes", int64(len(code.Code)))}

	case xdr.LedgerEntryTypeConfigSetting:
		setting := entry.Data.ConfigSetting
		if setting == nil {
			return nil
		}
		return []ledgerField{textField("ConfigSettingId", configSettingShortName(setting.ConfigSettingId))}

	case xdr.LedgerEntryTypeTtl:
		ttl := entry.Data.Ttl
		if ttl == nil {
			return nil
		}
		return []ledgerField{intField("LiveUntilLedgerSeq", int64(ttl.LiveUntilLedgerSeq))}
	}
	return nil
}

// describeLedgerEntry names an entry and identifies it for the effects listing.
func describeLedgerEntry(entry *xdr.LedgerEntry) (entryType, key, account string) {
	if entry == nil {
		return "LedgerEntry", "", ""
	}
	switch entry.Data.Type {
	case xdr.LedgerEntryTypeAccount:
		if entry.Data.Account == nil {
			break
		}
		address, err := entry.Data.Account.AccountId.GetAddress()
		if err != nil {
			break
		}
		return "AccountEntry", address, address
	case xdr.LedgerEntryTypeTrustline:
		if entry.Data.TrustLine == nil {
			break
		}
		address, err := entry.Data.TrustLine.AccountId.GetAddress()
		if err != nil {
			break
		}
		asset, err := trustlineAssetName(entry.Data.TrustLine.Asset)
		if err != nil {
			break
		}
		return "TrustLineEntry", address + "/" + asset, address
	case xdr.LedgerEntryTypeOffer:
		if entry.Data.Offer == nil {
			break
		}
		address, err := entry.Data.Offer.SellerId.GetAddress()
		if err != nil {
			break
		}
		return "OfferEntry", fmt.Sprintf("#%d by %s", entry.Data.Offer.OfferId, address), address
	case xdr.LedgerEntryTypeData:
		if entry.Data.Data == nil {
			break
		}
		address, err := entry.Data.Data.AccountId.GetAddress()
		if err != nil {
			break
		}
		return "DataEntry", fmt.Sprintf("%q for %s", entry.Data.Data.DataName, address), address
	case xdr.LedgerEntryTypeClaimableBalance:
		if entry.Data.ClaimableBalance == nil {
			break
		}
		return "ClaimableBalanceEntry", claimableBalanceIDLabel(entry.Data.ClaimableBalance.BalanceId), ""
	case xdr.LedgerEntryTypeLiquidityPool:
		if entry.Data.LiquidityPool == nil {
			break
		}
		return "LiquidityPoolEntry", "pool " + shortHashBytes(entry.Data.LiquidityPool.LiquidityPoolId[:]), ""
	case xdr.LedgerEntryTypeContractData:
		if entry.Data.ContractData == nil {
			break
		}
		contract, err := entry.Data.ContractData.Contract.String()
		if err != nil {
			break
		}
		return "ContractDataEntry", contract + " " + scvalShortKey(entry.Data.ContractData.Key), ""
	case xdr.LedgerEntryTypeContractCode:
		if entry.Data.ContractCode == nil {
			break
		}
		return "ContractCodeEntry", "code " + shortHashBytes(entry.Data.ContractCode.Hash[:]), ""
	case xdr.LedgerEntryTypeConfigSetting:
		if entry.Data.ConfigSetting == nil {
			break
		}
		return "ConfigSettingEntry", configSettingShortName(entry.Data.ConfigSetting.ConfigSettingId), ""
	case xdr.LedgerEntryTypeTtl:
		if entry.Data.Ttl == nil {
			break
		}
		return "TTLEntry", "ttl " + shortHashBytes(entry.Data.Ttl.KeyHash[:]), ""
	}
	return ledgerEntryTypeName(entry.Data.Type), "", ""
}

// describeLedgerKey names an entry that is only known by its key, which is all
// a LEDGER_ENTRY_REMOVED change carries.
func describeLedgerKey(key *xdr.LedgerKey) (entryType, label string) {
	if key == nil {
		return "LedgerEntry", ""
	}
	switch key.Type {
	case xdr.LedgerEntryTypeAccount:
		if key.Account == nil {
			break
		}
		if address, err := key.Account.AccountId.GetAddress(); err == nil {
			return "AccountEntry", address
		}
	case xdr.LedgerEntryTypeTrustline:
		if key.TrustLine == nil {
			break
		}
		address, err := key.TrustLine.AccountId.GetAddress()
		if err != nil {
			break
		}
		if asset, err := trustlineAssetName(key.TrustLine.Asset); err == nil {
			return "TrustLineEntry", address + "/" + asset
		}
		return "TrustLineEntry", address
	case xdr.LedgerEntryTypeOffer:
		if key.Offer == nil {
			break
		}
		if address, err := key.Offer.SellerId.GetAddress(); err == nil {
			return "OfferEntry", fmt.Sprintf("#%d by %s", key.Offer.OfferId, address)
		}
	case xdr.LedgerEntryTypeData:
		if key.Data == nil {
			break
		}
		if address, err := key.Data.AccountId.GetAddress(); err == nil {
			return "DataEntry", fmt.Sprintf("%q for %s", key.Data.DataName, address)
		}
	case xdr.LedgerEntryTypeClaimableBalance:
		if key.ClaimableBalance == nil {
			break
		}
		return "ClaimableBalanceEntry", claimableBalanceIDLabel(key.ClaimableBalance.BalanceId)
	case xdr.LedgerEntryTypeLiquidityPool:
		if key.LiquidityPool == nil {
			break
		}
		return "LiquidityPoolEntry", "pool " + shortHashBytes(key.LiquidityPool.LiquidityPoolId[:])
	case xdr.LedgerEntryTypeContractData:
		if key.ContractData == nil {
			break
		}
		if contract, err := key.ContractData.Contract.String(); err == nil {
			return "ContractDataEntry", contract + " " + scvalShortKey(key.ContractData.Key)
		}
	case xdr.LedgerEntryTypeContractCode:
		if key.ContractCode == nil {
			break
		}
		return "ContractCodeEntry", "code " + shortHashBytes(key.ContractCode.Hash[:])
	case xdr.LedgerEntryTypeConfigSetting:
		if key.ConfigSetting == nil {
			break
		}
		return "ConfigSettingEntry", configSettingShortName(key.ConfigSetting.ConfigSettingId)
	case xdr.LedgerEntryTypeTtl:
		if key.Ttl == nil {
			break
		}
		return "TTLEntry", "ttl " + shortHashBytes(key.Ttl.KeyHash[:])
	}
	return ledgerEntryTypeName(key.Type), ""
}

// ledgerEntryTypeName maps a LedgerEntryType to the XDR type name used
// elsewhere in the tool.
func ledgerEntryTypeName(t xdr.LedgerEntryType) string {
	switch t {
	case xdr.LedgerEntryTypeAccount:
		return "AccountEntry"
	case xdr.LedgerEntryTypeTrustline:
		return "TrustLineEntry"
	case xdr.LedgerEntryTypeOffer:
		return "OfferEntry"
	case xdr.LedgerEntryTypeData:
		return "DataEntry"
	case xdr.LedgerEntryTypeClaimableBalance:
		return "ClaimableBalanceEntry"
	case xdr.LedgerEntryTypeLiquidityPool:
		return "LiquidityPoolEntry"
	case xdr.LedgerEntryTypeContractData:
		return "ContractDataEntry"
	case xdr.LedgerEntryTypeContractCode:
		return "ContractCodeEntry"
	case xdr.LedgerEntryTypeConfigSetting:
		return "ConfigSettingEntry"
	case xdr.LedgerEntryTypeTtl:
		return "TTLEntry"
	default:
		return "LedgerEntry"
	}
}

// shortHash renders the first eight bytes of a hash as hex, which is enough to
// recognise an entry without making every line unreadable.
func shortHashBytes(hash []byte) string {
	const shown = 8
	if len(hash) <= shown {
		return fmt.Sprintf("%x", hash)
	}
	return fmt.Sprintf("%x…", hash[:shown])
}

// assetCode returns the display code of a classic asset, which is the unit of
// the amounts denominated in it.
func assetCode(asset xdr.Asset) string {
	switch asset.Type {
	case xdr.AssetTypeAssetTypeNative:
		return "XLM"
	case xdr.AssetTypeAssetTypeCreditAlphanum4:
		if asset.AlphaNum4 != nil {
			return strings.TrimRight(string(asset.AlphaNum4.AssetCode[:]), "\x00")
		}
	case xdr.AssetTypeAssetTypeCreditAlphanum12:
		if asset.AlphaNum12 != nil {
			return strings.TrimRight(string(asset.AlphaNum12.AssetCode[:]), "\x00")
		}
	}
	return ""
}

func trustlineAssetCode(asset xdr.TrustLineAsset) string {
	switch asset.Type {
	case xdr.AssetTypeAssetTypeNative:
		return "XLM"
	case xdr.AssetTypeAssetTypeCreditAlphanum4:
		if asset.AlphaNum4 != nil {
			return strings.TrimRight(string(asset.AlphaNum4.AssetCode[:]), "\x00")
		}
	case xdr.AssetTypeAssetTypeCreditAlphanum12:
		if asset.AlphaNum12 != nil {
			return strings.TrimRight(string(asset.AlphaNum12.AssetCode[:]), "\x00")
		}
	case xdr.AssetTypeAssetTypePoolShare:
		return "pool shares"
	}
	return ""
}
