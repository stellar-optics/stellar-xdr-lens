package lens

import (
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// An AccountEntry records four signing weights: the master key's weight and
// the low, medium and high thresholds that operations require. Cross-
// referencing those numbers against the signer list is the difference between
// knowing an account exists and knowing whether a key can authorize a
// transaction — which is what this file teaches the walker.
//
// The Thresholds field itself is a bare [4]byte that the generic walker would
// render as hex. A type enricher names the triplet, and a node hook on the
// surrounding AccountEntry adds the analysis that needs the full picture:
// whether the master key is locked (weight 0) and whether the available
// signing weight can satisfy the medium and high thresholds. Both paths stay
// offline and deterministic.
func init() {
	registerEnricher(reflect.TypeOf(xdr.Thresholds{}), enrichThresholds)
	nodeHooks[reflect.TypeOf(xdr.AccountEntry{})] = annotateAccountSignerThresholds
	nodeHooks[reflect.TypeOf(xdr.Signer{})] = annotateSignerNode
}

// annotateSignerNode attaches a human-readable note to a decoded Signer node
// so that the address and weight are visible without expanding sub-fields.
func annotateSignerNode(n *Node, v any) {
	s, ok := v.(xdr.Signer)
	if !ok {
		return
	}
	var label string
	if b, err := s.Key.MarshalBinary(); err == nil {
		label = hex.EncodeToString(b)
	}
	if addr, err := s.Key.GetAddress(); err == nil && addr != "" {
		label = addr
	}
	n.Note = fmt.Sprintf("%s (weight %d)", label, uint32(s.Weight))
}

// thresholdTripletNote renders the low/medium/high/master quartet the way
// developers refer to it outside the XDR.
func thresholdTripletNote(master, low, med, high byte) string {
	return fmt.Sprintf("low=%d med=%d high=%d master=%d", low, med, high, master)
}

// enrichThresholds renders the bare Thresholds array as its four named
// weights. It fires wherever a Thresholds value appears; the fuller analysis
// that also needs the signer list is attached by the AccountEntry node hook.
// The raw value stays the hex form the generic walker would have produced,
// so machine-readable output does not change shape.
func enrichThresholds(rv reflect.Value) (string, any, bool) {
	th, ok := rv.Interface().(xdr.Thresholds)
	if !ok {
		return "", nil, false
	}
	return thresholdTripletNote(th[0], th[1], th[2], th[3]), hex.EncodeToString(th[:]), true
}

// enrichSignerThresholds returns a note describing an account's threshold
// configuration, whether the master key is locked, and whether the signing
// weight available to the account can satisfy the medium and high thresholds.
//
// The reachable weight is the master weight (when non-zero) plus every
// configured signer's weight: that is the total an attacker or a wallet with
// all keys can accumulate. A locked master (weight 0) removes the master from
// that total, which is exactly the case where the co-signer weights matter
// most.
func enrichSignerThresholds(entry *xdr.AccountEntry) (string, bool) {
	if entry == nil {
		return "", false
	}
	master, low, med, high := AccountThresholds(entry)

	var coSigners uint32
	for _, s := range entry.Signers {
		coSigners += uint32(s.Weight)
	}
	reachable := coSigners
	if master > 0 {
		reachable += uint32(master)
	}

	var b strings.Builder
	b.WriteString(thresholdTripletNote(master, low, med, high))
	if master == 0 {
		b.WriteString("; master locked")
	}
	for _, level := range []struct {
		name string
		need uint8
	}{
		{ThresholdLevelMedium, med},
		{ThresholdLevelHigh, high},
	} {
		if reachable >= uint32(level.need) {
			fmt.Fprintf(&b, "; signers meet %s", level.name)
			continue
		}
		fmt.Fprintf(&b, "; signers cannot meet %s (need %d, have %d)",
			level.name, level.need, reachable)
	}
	return b.String(), true
}

// annotateAccountSignerThresholds attaches the full threshold analysis to the
// Thresholds leaf of a decoded AccountEntry. Notes only render on scalar
// leaves, so the analysis sits on Thresholds rather than on the account or
// the Signers list.
func annotateAccountSignerThresholds(n *Node, v any) {
	entry, ok := v.(xdr.AccountEntry)
	if !ok {
		return
	}
	note, ok := enrichSignerThresholds(&entry)
	if !ok {
		return
	}
	if t := n.Child("Thresholds"); t != nil {
		t.Note = note
	}
}

// DiagnoseSetOptions explains a set_options operation from its own parameters.
// A failed operation gets its deepened failure explanation plus any threshold
// or lockout warnings; a successful one gets only the warnings, since both
// problems are legal on-chain. The source account is not part of the operation,
// so use DiagnoseSetOptionsFromSource to detect an account signing for itself.
func DiagnoseSetOptions(op *xdr.SetOptionsOp, code xdr.SetOptionsResultCode) string {
	return DiagnoseSetOptionsFromSource("", op, code)
}

// DiagnoseSetOptionsFromSource is DiagnoseSetOptions for a known source account
// address. It returns an empty string for a nil operation, or for a successful
// operation with nothing to warn about.
func DiagnoseSetOptionsFromSource(source string, op *xdr.SetOptionsOp, code xdr.SetOptionsResultCode) string {
	if op == nil {
		return ""
	}
	r := ExplainCode(code.String())
	if r.Success {
		var warnings []string
		for _, w := range setOptionsWarnings(*op) {
			warnings = append(warnings, w.summary+" "+w.hint)
		}
		return strings.Join(warnings, " ")
	}
	return reasonDiagnosisText(deepenSetOptionsDiagnostics(source, *op, r))
}

// deepenSetOptionsDiagnostics extends the per-code set_options explanation with
// the signer and threshold problems visible in the operation body.
func deepenSetOptionsDiagnostics(source string, o xdr.SetOptionsOp, r Reason) Reason {
	r = deepenSetOptionsFailure(source, o, r)
	if r.Constant == "SetOptionsResultCodeSetOptionsBadSigner" && hasEmptySignedPayload(o) {
		r.Summary = "the signed-payload signer carries an empty payload; a signed-payload signer must commit to at least one byte"
		r.Hint = "Set a non-empty payload of up to 64 bytes on the signer key."
	}
	for _, w := range setOptionsWarnings(o) {
		r.Summary = strings.TrimSpace(r.Summary + " " + w.summary)
		r.Hint = strings.TrimSpace(r.Hint + " " + w.hint)
	}
	return r
}

// hasEmptySignedPayload reports whether the operation's signer is otherwise
// in range but is a signed-payload key without a payload.
func hasEmptySignedPayload(o xdr.SetOptionsOp) bool {
	if o.Signer == nil || o.Signer.Weight > 255 {
		return false
	}
	key := o.Signer.Key
	return key.Type == xdr.SignerKeyTypeSignerKeyTypeEd25519SignedPayload &&
		key.Ed25519SignedPayload != nil && len(key.Ed25519SignedPayload.Payload) == 0
}

// setOptionsWarning is a hazard in a set_options operation that the protocol
// does not reject.
type setOptionsWarning struct {
	summary string
	hint    string
}

// setOptionsWarnings collects the threshold ordering and master key lockout
// hazards in an operation.
func setOptionsWarnings(o xdr.SetOptionsOp) []setOptionsWarning {
	var warnings []setOptionsWarning
	if violations := thresholdOrderViolations(o); len(violations) > 0 {
		warnings = append(warnings, setOptionsWarning{
			summary: fmt.Sprintf(
				"Threshold hierarchy violation: %s. The protocol accepts this ordering, but a higher tier then needs less signing weight than a lower one.",
				strings.Join(violations, ", ")),
			hint: "Keep low <= med <= high.",
		})
	}
	if w, ok := masterLockoutWarning(o); ok {
		warnings = append(warnings, w)
	}
	return warnings
}

// thresholdOrderViolations names each pair of thresholds set by the operation
// that breaks low <= med <= high. Low and high are only compared directly when
// the operation leaves med unset, because med otherwise reports the break.
func thresholdOrderViolations(o xdr.SetOptionsOp) []string {
	var violations []string
	exceeds := func(aName string, a *xdr.Uint32, bName string, b *xdr.Uint32) {
		if a != nil && b != nil && *a > *b {
			violations = append(violations, fmt.Sprintf("%s=%d > %s=%d", aName, *a, bName, *b))
		}
	}
	exceeds("low", o.LowThreshold, "med", o.MedThreshold)
	exceeds("med", o.MedThreshold, "high", o.HighThreshold)
	if o.MedThreshold == nil {
		exceeds("low", o.LowThreshold, "high", o.HighThreshold)
	}
	return violations
}

// masterLockoutWarning detects an operation that disables the master key
// without leaving enough signing weight behind. Changing signers needs the high
// threshold, so an account that cannot reach it can never be repaired. Signers
// already on the account are not visible in the operation, so the warning says
// how much weight they would have to supply.
func masterLockoutWarning(o xdr.SetOptionsOp) (setOptionsWarning, bool) {
	if o.MasterWeight == nil || *o.MasterWeight != 0 {
		return setOptionsWarning{}, false
	}
	var added uint32
	if o.Signer != nil && o.Signer.Weight <= 255 {
		added = uint32(o.Signer.Weight)
	}
	hint := "Add signers that reach the high threshold before setting the master weight to 0."
	if o.HighThreshold == nil {
		if added > 0 {
			return setOptionsWarning{}, false
		}
		return setOptionsWarning{
			summary: "Master key lockout risk: master=0 disables the master key and this operation adds no signer weight, so the account is locked unless its existing signers meet the high threshold.",
			hint:    hint,
		}, true
	}
	// Even a zero threshold needs one signature from a key with weight.
	required := max(uint32(*o.HighThreshold), 1)
	if added >= required {
		return setOptionsWarning{}, false
	}
	return setOptionsWarning{
		summary: fmt.Sprintf(
			"Master key lockout risk: master=0 disables the master key and this operation provides signer weight %d against high=%d, so the account is locked unless its existing signers supply the remaining %d.",
			added, *o.HighThreshold, required-added),
		hint: hint,
	}, true
}

// ValidateThresholdWeight validates that a threshold or signer weight fits in [0, 255].
func ValidateThresholdWeight(v any, field string) (xdr.Uint32, error) {
	n, err := CoerceInt64(v)
	if err != nil {
		return 0, fmt.Errorf("%w: %s: %w", ErrInvalidTxSpec, field, err)
	}
	if n < 0 || n > 255 {
		return 0, fmt.Errorf("%w: %s %d out of valid range [0, 255]", ErrInvalidTxSpec, field, n)
	}
	return xdr.Uint32(n), nil
}

// ValidateThresholdRange is a SchemaRule.Custom validator for 0-255 thresholds and weights.
func ValidateThresholdRange(v any, path string) error {
	_, err := ValidateThresholdWeight(v, path)
	return err
}

// ParseSignerKey parses a Stellar strkey (G..., T..., X..., P...), 32-byte hex string,
// or typed map into an xdr.SignerKey.
func ParseSignerKey(v any) (xdr.SignerKey, error) {
	var zero xdr.SignerKey
	if v == nil {
		return zero, fmt.Errorf("%w: signer key cannot be nil", ErrInvalidTxSpec)
	}

	switch val := v.(type) {
	case xdr.SignerKey:
		return val, nil
	case *xdr.SignerKey:
		if val == nil {
			return zero, fmt.Errorf("%w: signer key cannot be nil", ErrInvalidTxSpec)
		}
		return *val, nil
	case string:
		s := strings.TrimSpace(val)
		if s == "" {
			return zero, fmt.Errorf("%w: empty signer key", ErrInvalidTxSpec)
		}
		switch {
		case strings.HasPrefix(s, "G") && len(s) == 56:
			raw, err := strkey.Decode(strkey.VersionByteAccountID, s)
			if err != nil {
				return zero, fmt.Errorf("%w: invalid ed25519 signer key %q: %w", ErrInvalidTxSpec, s, err)
			}
			if len(raw) != 32 {
				return zero, fmt.Errorf("%w: invalid ed25519 signer key %q: expected 32 bytes, got %d", ErrInvalidTxSpec, s, len(raw))
			}
			var k xdr.Uint256
			copy(k[:], raw)
			return xdr.NewSignerKey(xdr.SignerKeyTypeSignerKeyTypeEd25519, k)
		case strings.HasPrefix(s, "T") && len(s) == 56:
			raw, err := strkey.Decode(strkey.VersionByteHashTx, s)
			if err != nil {
				return zero, fmt.Errorf("%w: invalid pre-auth tx signer key %q: %w", ErrInvalidTxSpec, s, err)
			}
			if len(raw) != 32 {
				return zero, fmt.Errorf("%w: invalid pre-auth tx signer key %q: expected 32 bytes, got %d", ErrInvalidTxSpec, s, len(raw))
			}
			var k xdr.Uint256
			copy(k[:], raw)
			return xdr.NewSignerKey(xdr.SignerKeyTypeSignerKeyTypePreAuthTx, k)
		case strings.HasPrefix(s, "X") && len(s) == 56:
			raw, err := strkey.Decode(strkey.VersionByteHashX, s)
			if err != nil {
				return zero, fmt.Errorf("%w: invalid hash-x signer key %q: %w", ErrInvalidTxSpec, s, err)
			}
			if len(raw) != 32 {
				return zero, fmt.Errorf("%w: invalid hash-x signer key %q: expected 32 bytes, got %d", ErrInvalidTxSpec, s, len(raw))
			}
			var k xdr.Uint256
			copy(k[:], raw)
			return xdr.NewSignerKey(xdr.SignerKeyTypeSignerKeyTypeHashX, k)
		case strings.HasPrefix(s, "P"):
			raw, err := strkey.Decode(strkey.VersionByteSignedPayload, s)
			if err != nil {
				return zero, fmt.Errorf("%w: invalid signed-payload signer key %q: %w", ErrInvalidTxSpec, s, err)
			}
			var sp xdr.SignerKeyEd25519SignedPayload
			if err := sp.UnmarshalBinary(raw); err != nil {
				return zero, fmt.Errorf("%w: invalid signed-payload signer body: %w", ErrInvalidTxSpec, err)
			}
			return xdr.NewSignerKey(xdr.SignerKeyTypeSignerKeyTypeEd25519SignedPayload, sp)
		default:
			h, err := CoerceHash(s)
			if err != nil {
				return zero, fmt.Errorf("%w: invalid signer key %q: %w", ErrInvalidTxSpec, s, err)
			}
			return xdr.NewSignerKey(xdr.SignerKeyTypeSignerKeyTypeEd25519, xdr.Uint256(h))
		}
	case map[string]any:
		var typRaw string
		if s, ok := val["type"].(string); ok {
			typRaw = s
		}
		valRaw := val["value"]
		if valRaw == nil {
			valRaw = val["key"]
		}
		if typRaw == "" && valRaw != nil {
			return ParseSignerKey(valRaw)
		}
		switch strings.ToLower(strings.TrimSpace(typRaw)) {
		case "ed25519":
			h, err := CoerceHash(valRaw)
			if err != nil {
				return ParseSignerKey(valRaw)
			}
			return xdr.NewSignerKey(xdr.SignerKeyTypeSignerKeyTypeEd25519, xdr.Uint256(h))
		case "pre_auth_tx", "preauthtx":
			h, err := CoerceHash(valRaw)
			if err != nil {
				return zero, fmt.Errorf("%w: pre_auth_tx signer key: %w", ErrInvalidTxSpec, err)
			}
			return xdr.NewSignerKey(xdr.SignerKeyTypeSignerKeyTypePreAuthTx, xdr.Uint256(h))
		case "hash_x", "hashx", "sha256_hash":
			h, err := CoerceHash(valRaw)
			if err != nil {
				return zero, fmt.Errorf("%w: hash_x signer key: %w", ErrInvalidTxSpec, err)
			}
			return xdr.NewSignerKey(xdr.SignerKeyTypeSignerKeyTypeHashX, xdr.Uint256(h))
		case "signed_payload", "ed25519_signed_payload":
			edKey := val["ed25519"]
			if edKey == nil {
				edKey = valRaw
			}
			acc, err := CoerceAccountID(edKey)
			if err != nil || acc.Ed25519 == nil {
				return zero, fmt.Errorf("%w: signed_payload ed25519 key: %w", ErrInvalidTxSpec, err)
			}
			payload, err := CoerceBytes(val["payload"])
			if err != nil {
				return zero, fmt.Errorf("%w: signed_payload payload: %w", ErrInvalidTxSpec, err)
			}
			return xdr.NewSignerKey(xdr.SignerKeyTypeSignerKeyTypeEd25519SignedPayload, xdr.SignerKeyEd25519SignedPayload{
				Ed25519: *acc.Ed25519,
				Payload: payload,
			})
		default:
			return zero, fmt.Errorf("%w: unsupported signer key type %q", ErrInvalidTxSpec, typRaw)
		}
	default:
		return zero, fmt.Errorf("%w: unsupported signer key type %T", ErrInvalidTxSpec, v)
	}
}

// ParseSigner parses a signer object {"key": ..., "weight": ...} into *xdr.Signer.
func ParseSigner(v any) (*xdr.Signer, error) {
	if v == nil {
		return nil, nil
	}
	switch val := v.(type) {
	case *xdr.Signer:
		return val, nil
	case xdr.Signer:
		cp := val
		return &cp, nil
	case map[string]any:
		keyVal, ok := val["key"]
		if !ok {
			keyVal = val["Key"]
		}
		if keyVal == nil {
			return nil, fmt.Errorf("%w: signer requires 'key'", ErrInvalidTxSpec)
		}
		key, err := ParseSignerKey(keyVal)
		if err != nil {
			return nil, err
		}
		weightVal, ok := val["weight"]
		if !ok {
			weightVal = val["Weight"]
		}
		if weightVal == nil {
			return nil, fmt.Errorf("%w: signer requires 'weight'", ErrInvalidTxSpec)
		}
		weight, err := ValidateThresholdWeight(weightVal, "signer.weight")
		if err != nil {
			return nil, err
		}
		return &xdr.Signer{
			Key:    key,
			Weight: weight,
		}, nil
	default:
		return nil, fmt.Errorf("%w: signer must be an object with 'key' and 'weight', got %T", ErrInvalidTxSpec, v)
	}
}

// ParseAccountFlags parses account flag bitmasks from integers or flag name strings/slices.
func ParseAccountFlags(v any) (xdr.Uint32, error) {
	if v == nil {
		return 0, fmt.Errorf("%w: account flags cannot be nil", ErrInvalidTxSpec)
	}
	switch val := v.(type) {
	case string:
		return parseSingleAccountFlag(val)
	case []string:
		var mask uint32
		for _, item := range val {
			f, err := parseSingleAccountFlag(item)
			if err != nil {
				return 0, err
			}
			mask |= uint32(f)
		}
		return xdr.Uint32(mask), nil
	case []any:
		var mask uint32
		for _, item := range val {
			f, err := ParseAccountFlags(item)
			if err != nil {
				return 0, err
			}
			mask |= uint32(f)
		}
		return xdr.Uint32(mask), nil
	default:
		u, err := CoerceUint32(v)
		if err != nil {
			return 0, fmt.Errorf("%w: account flags: %w", ErrInvalidTxSpec, err)
		}
		return xdr.Uint32(u), nil
	}
}

func parseSingleAccountFlag(s string) (xdr.Uint32, error) {
	trimmed := strings.ToLower(strings.TrimSpace(s))
	switch trimmed {
	case "auth_required", "auth_required_flag":
		return xdr.Uint32(xdr.AccountFlagsAuthRequiredFlag), nil
	case "auth_revocable", "auth_revocable_flag":
		return xdr.Uint32(xdr.AccountFlagsAuthRevocableFlag), nil
	case "auth_immutable", "auth_immutable_flag":
		return xdr.Uint32(xdr.AccountFlagsAuthImmutableFlag), nil
	case "auth_clawback_enabled", "auth_clawback_enabled_flag":
		return xdr.Uint32(xdr.AccountFlagsAuthClawbackEnabledFlag), nil
	default:
		u, err := CoerceUint32(trimmed)
		if err != nil {
			return 0, fmt.Errorf("%w: unknown account flag %q", ErrInvalidTxSpec, s)
		}
		return xdr.Uint32(u), nil
	}
}
