package lens

import (
	"fmt"
	"reflect"

	"github.com/stellar/go-stellar-sdk/xdr"
)

func init() {
	registerEnricher(reflect.TypeOf(xdr.ContractDataDurability(0)), enrichContractDataDurability)
	registerEnricher(reflect.TypeOf(xdr.ScVal{}), enrichStorageKey)
	nodeHooks[reflect.TypeOf(xdr.ContractDataEntry{})] = decorateContractDataEntrySAC
	nodeHooks[reflect.TypeOf(xdr.LedgerKeyContractData{})] = decorateLedgerKeyContractDataSAC
	registerDerivedNodeFields(reflect.TypeOf(xdr.ContractDataEntry{}), "StorageKey")
	registerDerivedNodeFields(reflect.TypeOf(xdr.LedgerKeyContractData{}), "StorageKey")
}

// enrichContractDataDurability renders a contract data entry's storage
// durability in the terms the Soroban documentation uses: "persistent" for
// storage that survives its entry expiring, and "temporary" for storage that
// does not. Instance storage is recorded as persistent on the wire and is
// recognised by its key, which enrichStorageKey names.
func enrichContractDataDurability(rv reflect.Value) (display string, raw any, ok bool) {
	d, valid := rv.Interface().(xdr.ContractDataDurability)
	if !valid {
		return "", nil, false
	}
	switch d {
	case xdr.ContractDataDurabilityPersistent:
		return "", "persistent", true
	case xdr.ContractDataDurabilityTemporary:
		return "", "temporary", true
	default:
		return "", nil, false
	}
}

// enrichStorageKey names the special ScVal ledger keys that identify Soroban
// storage entries. The contract instance key is what marks an entry as
// instance storage: it is recorded with persistent durability, so the key is
// the only signal that separates instance from plain persistent storage. The
// nonce key keeps its nonce, which is the part callers actually need.
//
// Every other ScVal declines here and keeps the structural rendering, which
// stays machine-readable without a contract spec — the same trade-off the
// roadmap documents for Soroban values generally.
func enrichStorageKey(rv reflect.Value) (display string, raw any, ok bool) {
	key, valid := rv.Interface().(xdr.ScVal)
	if !valid {
		return "", nil, false
	}
	switch key.Type {
	case xdr.ScValTypeScvLedgerKeyContractInstance:
		return "", "instance storage key", true
	case xdr.ScValTypeScvLedgerKeyNonce:
		// A malformed nonce key (missing arm) panics inside the accessor;
		// enrich recovers and the generic rendering takes over.
		return "", fmt.Sprintf("nonce key: %d", key.MustNonceKey().Nonce), true
	default:
		return "", nil, false
	}
}

// SAC storage key kinds, the first element of the Vec that keys an entry in a
// Stellar Asset Contract's storage.
const (
	sACKeyAllowance = "Allowance"
	sACKeyBalance   = "Balance"
	sACKeyState     = "State"
	sACKeyAdmin     = "Admin"
)

// SACStorageKey is a recognised Stellar Asset Contract storage key.
type sACStorageKey struct {
	// Kind is one of the SACKey constants.
	Kind string `json:"kind"`
	// Holder is the balance or state holder (Balance and State keys).
	Holder string `json:"holder,omitempty"`
	// From and Spender identify an Allowance key.
	From    string `json:"from,omitempty"`
	Spender string `json:"spender,omitempty"`
}

// Description renders the key in plain English, such as
// "SAC Balance: G..." or "SAC Allowance: G... -> C...".
func (k sACStorageKey) Description() string {
	switch k.Kind {
	case sACKeyAllowance:
		return "SAC Allowance: " + k.From + " -> " + k.Spender
	case sACKeyBalance, sACKeyState:
		return "SAC " + k.Kind + ": " + k.Holder
	default:
		return "SAC " + k.Kind
	}
}

// ParseSACStorageKey recognises the storage keys a Stellar Asset Contract
// uses: Vec[Symbol("Balance"), Address], Vec[Symbol("State"), Address],
// Vec[Symbol("Admin")] and Allowance. The Allowance key is accepted in both
// shapes seen in practice: the flat Vec[Symbol("Allowance"), Address(from),
// Address(spender)] and the contract-type encoding Vec[Symbol("Allowance"),
// Map{from, spender}]. Anything else, including a Vec of the right shape with
// non-address elements, is reported as not recognised.
//
// The encoding is shared by any contract that uses the same DataKey enum, so a
// custom token contract's keys are labelled "SAC" too.
func ParseSACStorageKey(key xdr.ScVal) (sACStorageKey, bool) {
	if key.Type != xdr.ScValTypeScvVec || key.Vec == nil || *key.Vec == nil {
		return sACStorageKey{}, false
	}
	elems := **key.Vec
	if len(elems) == 0 || elems[0].Type != xdr.ScValTypeScvSymbol || elems[0].Sym == nil {
		return sACStorageKey{}, false
	}
	kind := string(*elems[0].Sym)
	switch kind {
	case sACKeyAdmin:
		if len(elems) == 1 {
			return sACStorageKey{Kind: kind}, true
		}
	case sACKeyBalance, sACKeyState:
		if len(elems) == 2 {
			if holder, ok := scValAddress(elems[1]); ok {
				return sACStorageKey{Kind: kind, Holder: holder}, true
			}
		}
	case sACKeyAllowance:
		switch len(elems) {
		case 3:
			from, okFrom := scValAddress(elems[1])
			spender, okSpender := scValAddress(elems[2])
			if okFrom && okSpender {
				return sACStorageKey{Kind: kind, From: from, Spender: spender}, true
			}
		case 2:
			if from, spender, ok := allowanceMapAddresses(elems[1]); ok {
				return sACStorageKey{Kind: kind, From: from, Spender: spender}, true
			}
		}
	}
	return sACStorageKey{}, false
}

func scValAddress(v xdr.ScVal) (string, bool) {
	if v.Type != xdr.ScValTypeScvAddress || v.Address == nil {
		return "", false
	}
	s, err := v.Address.String()
	if err != nil || s == "" {
		return "", false
	}
	return s, true
}

// allowanceMapAddresses reads the {from, spender} map of an AllowanceDataKey.
func allowanceMapAddresses(v xdr.ScVal) (from, spender string, ok bool) {
	if v.Type != xdr.ScValTypeScvMap || v.Map == nil || *v.Map == nil {
		return "", "", false
	}
	var haveFrom, haveSpender bool
	for _, entry := range **v.Map {
		if entry.Key.Type != xdr.ScValTypeScvSymbol || entry.Key.Sym == nil {
			return "", "", false
		}
		addr, isAddr := scValAddress(entry.Val)
		if !isAddr {
			return "", "", false
		}
		switch string(*entry.Key.Sym) {
		case "from":
			from, haveFrom = addr, true
		case "spender":
			spender, haveSpender = addr, true
		default:
			return "", "", false
		}
	}
	return from, spender, haveFrom && haveSpender
}

// decorateSACKeyNode appends a StorageKey description to a contract data node
// whose key is a recognised SAC storage key. Other entries are left untouched.
func decorateSACKeyNode(n *Node, key xdr.ScVal) {
	if k, ok := ParseSACStorageKey(key); ok {
		n.Children = append(n.Children, &Node{Name: "StorageKey", Kind: KindScalar, Value: k.Description()})
	}
}

func decorateContractDataEntrySAC(n *Node, v any) {
	if entry, ok := v.(xdr.ContractDataEntry); ok {
		decorateSACKeyNode(n, entry.Key)
	}
}

func decorateLedgerKeyContractDataSAC(n *Node, v any) {
	if key, ok := v.(xdr.LedgerKeyContractData); ok {
		decorateSACKeyNode(n, key.Key)
	}
}
