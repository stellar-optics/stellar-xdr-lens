package lens

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// ErrValidationFailed indicates that input JSON does not conform to the expected schema.
var ErrValidationFailed = errors.New("validation failed")

// ErrInvalidPrecondition indicates transaction preconditions that can never be satisfied.
var errInvalidPrecondition = errors.New("invalid precondition")

// ValidationError records a schema violation at a specific path.
type validationError struct {
	Path    string
	Message string
	Err     error
}

func (e validationError) Error() string {
	var fieldErr *FieldValidationError
	if errors.As(e.Err, &fieldErr) {
		return fieldErr.Error()
	}
	if e.Path != "" {
		return fmt.Sprintf("validation error at %q: %s", e.Path, e.Message)
	}
	return fmt.Sprintf("validation error: %s", e.Message)
}

func (e validationError) Unwrap() error {
	if e.Err != nil {
		return e.Err
	}
	return ErrValidationFailed
}

// ValidationErrors is a collection of schema violations.
type validationErrors []validationError

func (ve validationErrors) Error() string {
	if len(ve) == 0 {
		return "no validation errors"
	}
	if len(ve) == 1 {
		return ve[0].Error()
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d validation errors:\n", len(ve))
	for _, e := range ve {
		sb.WriteString("  - ")
		sb.WriteString(e.Error())
		sb.WriteByte('\n')
	}
	return strings.TrimRight(sb.String(), "\n")
}

func (ve validationErrors) Is(target error) bool {
	return errors.Is(target, ErrValidationFailed)
}

// Unwrap exposes each violation so errors.As can reach the underlying FieldValidationError.
func (ve validationErrors) Unwrap() []error {
	errs := make([]error, len(ve))
	for i, e := range ve {
		errs[i] = e
	}
	return errs
}

// newValidationFieldError builds a ValidationError that carries a FieldValidationError
// naming the offending path, expected schema type, and actual value.
func newValidationFieldError(path, expected string, actual any, message string) validationError {
	fieldErr := &FieldValidationError{
		Path:     path,
		Expected: expected,
		Message:  message,
	}
	if actual != nil {
		fieldErr.Actual = FormatActualValue(actual)
	}
	return validationError{Path: path, Message: fieldErr.Detail(), Err: fieldErr}
}

// SchemaRule defines validation constraints on a JSON property or element.
type SchemaRule struct {
	// Type specifies the expected primitive type: "string", "number", "integer", "boolean", "object", "array", "any".
	Type string
	// Required indicates if the property must be present and non-nil.
	Required bool
	// DisallowUnknown when set on an "object" rule flags any undeclared keys as errors.
	DisallowUnknown bool
	// Properties defines rules for child fields when Type is "object".
	Properties map[string]*SchemaRule
	// Aliases maps alternate field names (e.g. "sourceAccount" -> "source_account").
	Aliases map[string]string
	// Items defines rules for array elements when Type is "array".
	Items *SchemaRule
	// Enum specifies allowed discrete values.
	Enum []any
	// Pattern validates string values against a regular expression.
	Pattern *regexp.Regexp
	// Custom allows domain-specific validations (e.g. strkey checksums).
	Custom func(val any, path string) error
}

// ValidateJSON parses raw JSON and validates it against the rule.
func ValidateJSON(data []byte, schema *SchemaRule) error {
	if len(data) == 0 {
		return validationError{Message: "empty JSON payload", Err: ErrValidationFailed}
	}
	var root any
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return validationError{Message: fmt.Sprintf("invalid JSON syntax: %v", err), Err: ErrValidationFailed}
	}
	return validateValue(root, schema, "")
}

// ValidateValue checks a decoded value against the schema rule.
func validateValue(val any, rule *SchemaRule, path string) error {
	var errs validationErrors

	if rule == nil {
		return nil
	}

	if val == nil {
		if rule.Required {
			return newValidationFieldError(path, "", nil, "required field is missing or null")
		}
		return nil
	}

	// Type checking
	switch rule.Type {
	case "string":
		strVal, ok := val.(string)
		if !ok {
			errs = append(errs, newValidationFieldError(path, "string", val, ""))
			return errs
		}
		if rule.Pattern != nil && !rule.Pattern.MatchString(strVal) {
			errs = append(errs, newValidationFieldError(path, "string matching "+rule.Pattern.String(), val,
				fmt.Sprintf("string %q does not match pattern %s", strVal, rule.Pattern.String())))
		}
	case "integer":
		if _, err := CoerceInt64(val); err != nil {
			errs = append(errs, newValidationFieldError(path, "integer", val, ""))
			return errs
		}
	case "number":
		switch v := val.(type) {
		case float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, json.Number:
			// ok
		case string:
			if _, err := CoerceInt64(v); err != nil {
				errs = append(errs, newValidationFieldError(path, "number", val, ""))
				return errs
			}
		default:
			errs = append(errs, newValidationFieldError(path, "number", val, ""))
			return errs
		}
	case "boolean":
		if _, ok := val.(bool); !ok {
			if _, err := CoerceBool(val); err != nil {
				errs = append(errs, newValidationFieldError(path, "boolean", val, ""))
				return errs
			}
		}
	case "array":
		slice, ok := val.([]any)
		if !ok {
			errs = append(errs, newValidationFieldError(path, "array", val, ""))
			return errs
		}
		if rule.Items != nil {
			for i, item := range slice {
				elemPath := fmt.Sprintf("%s[%d]", path, i)
				if err := validateValue(item, rule.Items, elemPath); err != nil {
					var subErrs validationErrors
					var ve validationError
					if errors.As(err, &subErrs) {
						errs = append(errs, subErrs...)
					} else if errors.As(err, &ve) {
						errs = append(errs, ve)
					}
				}
			}
		}
	case "object":
		m, ok := val.(map[string]any)
		if !ok {
			errs = append(errs, newValidationFieldError(path, "object", val, ""))
			return errs
		}

		canonical := make(map[string]any)
		for k, v := range m {
			targetKey := k
			if rule.Aliases != nil {
				if mapped, ok := rule.Aliases[k]; ok {
					targetKey = mapped
				}
			}
			canonical[targetKey] = v
		}

		// Check for unknown fields if strict
		if rule.DisallowUnknown && rule.Properties != nil {
			for k := range m {
				origKey := k
				targetKey := k
				if rule.Aliases != nil {
					if mapped, ok := rule.Aliases[k]; ok {
						targetKey = mapped
					}
				}
				if _, allowed := rule.Properties[targetKey]; !allowed {
					childPath := joinPath(path, origKey)
					errs = append(errs, newValidationFieldError(childPath, "", nil, fmt.Sprintf("unexpected field %q", origKey)))
				}
			}
		}

		// Validate declared properties
		if rule.Properties != nil {
			for propKey, propRule := range rule.Properties {
				childPath := joinPath(path, propKey)
				propVal, exists := canonical[propKey]
				if !exists || propVal == nil {
					if propRule.Required {
						errs = append(errs, newValidationFieldError(childPath, "", nil, fmt.Sprintf("missing required field %q", propKey)))
					}
					continue
				}
				if err := validateValue(propVal, propRule, childPath); err != nil {
					var subErrs validationErrors
					var ve validationError
					if errors.As(err, &subErrs) {
						errs = append(errs, subErrs...)
					} else if errors.As(err, &ve) {
						errs = append(errs, ve)
					}
				}
			}
		}
	}

	// Enum checking
	if len(rule.Enum) > 0 {
		matched := false
		for _, e := range rule.Enum {
			if fmt.Sprintf("%v", e) == fmt.Sprintf("%v", val) {
				matched = true
				break
			}
		}
		if !matched {
			errs = append(errs, newValidationFieldError(path, "", nil, fmt.Sprintf("value %v is not one of allowed enum values %v", val, rule.Enum)))
		}
	}

	// Custom validation hook
	if rule.Custom != nil {
		if err := rule.Custom(val, path); err != nil {
			var fieldErr *FieldValidationError
			if errors.As(err, &fieldErr) {
				errs = append(errs, validationError{Path: fieldErr.Path, Message: fieldErr.Detail(), Err: fieldErr})
			} else {
				errs = append(errs, newValidationFieldError(path, "", nil, err.Error()))
			}
		}
	}

	if len(errs) > 0 {
		return errs
	}
	return nil
}

func joinPath(base, child string) string {
	if base == "" {
		return child
	}
	return base + "." + child
}

// ValidateAccountAddress verifies that a string is a valid Ed25519 account ID (G...) or Muxed account (M...).
func validateAccountAddress(v any, path string) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("account address must be string, got %T", v)
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "G") && len(s) == 56 {
		if _, err := strkey.Decode(strkey.VersionByteAccountID, s); err != nil {
			return fmt.Errorf("invalid Stellar account ID: %w", err)
		}
		return nil
	}
	if strings.HasPrefix(s, "M") {
		if _, err := strkey.DecodeMuxedAccount(s); err != nil {
			return fmt.Errorf("invalid Stellar muxed account: %w", err)
		}
		return nil
	}
	return fmt.Errorf("invalid address %q: must start with 'G' (56 chars) or 'M'", s)
}

// ValidateContractAddress verifies that a string is a valid Soroban contract address (C...).
func validateContractAddress(v any, path string) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("contract address must be string, got %T", v)
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "C") && len(s) == 56 {
		if _, err := strkey.Decode(strkey.VersionByteContract, s); err != nil {
			return fmt.Errorf("invalid Soroban contract address: %w", err)
		}
		return nil
	}
	return fmt.Errorf("invalid contract address %q: must start with 'C' (56 chars)", s)
}

// ValidateNonNegativeNumber verifies a number is >= 0.
func validateNonNegativeNumber(v any, path string) error {
	n, err := CoerceInt64(v)
	if err != nil {
		return err
	}
	if n < 0 {
		return fmt.Errorf("value %d must be greater than or equal to 0", n)
	}
	return nil
}

// ValidatePositiveAmount verifies an amount is > 0.
func validatePositiveAmount(v any, path string) error {
	n, err := CoerceAmount(v)
	if err != nil {
		return err
	}
	if n <= 0 {
		return fmt.Errorf("amount %d must be positive (> 0)", n)
	}
	return nil
}

// ValidatePreconditions checks that transaction preconditions are internally consistent
// and can be satisfied. It rejects reversed time or ledger bounds, where the minimum
// lies beyond an explicit maximum, with an error wrapping ErrInvalidPrecondition.
func ValidatePreconditions(preconds *xdr.Preconditions) error {
	if preconds == nil {
		return nil
	}

	switch preconds.Type {
	case xdr.PreconditionTypePrecondNone:
		return nil
	case xdr.PreconditionTypePrecondTime:
		if preconds.TimeBounds == nil {
			return fmt.Errorf("%w: PRECOND_TIME requires time bounds", errInvalidPrecondition)
		}
		return ValidateTimeBounds(preconds.TimeBounds)
	case xdr.PreconditionTypePrecondV2:
		if preconds.V2 == nil {
			return fmt.Errorf("%w: PRECOND_V2 requires a v2 precondition body", errInvalidPrecondition)
		}
		if err := ValidateTimeBounds(preconds.V2.TimeBounds); err != nil {
			return err
		}
		return validateLedgerBounds(preconds.V2.LedgerBounds)
	default:
		return fmt.Errorf("%w: unrecognized precondition type %d", errInvalidPrecondition, int32(preconds.Type))
	}
}

// ValidateTimeBounds checks that min_time does not exceed an explicit max_time.
// A max_time of 0 means the bounds have no upper limit.
func ValidateTimeBounds(tb *xdr.TimeBounds) error {
	if tb == nil {
		return nil
	}
	if tb.MaxTime > 0 && tb.MinTime > tb.MaxTime {
		return fmt.Errorf("%w: time bounds min_time %d exceeds max_time %d", errInvalidPrecondition, int64(tb.MinTime), int64(tb.MaxTime))
	}
	return nil
}

// ValidateLedgerBounds checks that min_ledger does not exceed an explicit max_ledger.
// A max_ledger of 0 means the bounds have no upper limit.
func validateLedgerBounds(lb *xdr.LedgerBounds) error {
	if lb == nil {
		return nil
	}
	if lb.MaxLedger > 0 && lb.MinLedger > lb.MaxLedger {
		return fmt.Errorf("%w: ledger bounds min_ledger %d exceeds max_ledger %d", errInvalidPrecondition, uint32(lb.MinLedger), uint32(lb.MaxLedger))
	}
	return nil
}

// StrictTxSpecSchema returns a strict validation schema for TransactionEnvelope JSON templates.
func StrictTxSpecSchema() *SchemaRule {
	return &SchemaRule{
		Type:            "object",
		DisallowUnknown: true,
		Aliases: map[string]string{
			"sourceAccount":  "source_account",
			"source":         "source_account",
			"seqNum":         "sequence",
			"sequenceNumber": "sequence",
			"timeBounds":     "time_bounds",
			"ledgerBounds":   "ledger_bounds",
			"sorobanData":    "soroban_data",
			"extraSigners":   "extra_signers",
			"feeBump":        "fee_bump",
		},
		Properties: map[string]*SchemaRule{
			"source_account": {
				Type:     "string",
				Required: true,
				Custom:   validateAccountAddress,
			},
			"fee": {
				Type:     "number",
				Required: true,
				Custom:   validateNonNegativeNumber,
			},
			"sequence": {
				Type:     "integer",
				Required: true,
				Custom:   validateNonNegativeNumber,
			},
			"memo": {
				Type: "any",
			},
			"time_bounds": {
				Type:            "object",
				DisallowUnknown: true,
				Aliases: map[string]string{
					"minTime": "min",
					"maxTime": "max",
				},
				Properties: map[string]*SchemaRule{
					"min": {Type: "integer", Custom: validateNonNegativeNumber},
					"max": {Type: "integer", Custom: validateNonNegativeNumber},
				},
			},
			"ledger_bounds": {
				Type:            "object",
				DisallowUnknown: true,
				Properties: map[string]*SchemaRule{
					"min": {Type: "integer", Custom: validateNonNegativeNumber},
					"max": {Type: "integer", Custom: validateNonNegativeNumber},
				},
			},
			"min_seq_num": {
				Type:   "integer",
				Custom: validateNonNegativeNumber,
			},
			"min_seq_age": {
				Type:   "integer",
				Custom: validateNonNegativeNumber,
			},
			"min_seq_ledger_gap": {
				Type:   "integer",
				Custom: validateNonNegativeNumber,
			},
			"extra_signers": {
				Type:  "array",
				Items: &SchemaRule{Type: "string"},
			},
			"operations": {
				Type:     "array",
				Required: true,
				Items:    OperationSpecSchema(),
			},
			"signatures": {
				Type: "array",
				Items: &SchemaRule{
					Type:            "object",
					DisallowUnknown: true,
					Properties: map[string]*SchemaRule{
						"hint":      {Type: "string"},
						"signature": {Type: "string", Required: true},
					},
				},
			},
			"soroban_data": {
				Type:            "object",
				DisallowUnknown: true,
				Aliases: map[string]string{
					"resourceFee":     "resource_fee",
					"diskReadBytes":   "disk_read_bytes",
					"writeBytes":      "write_bytes",
					"readOnly":        "read_only",
					"readWrite":       "read_write",
					"archivedEntries": "archived_entries",
				},
				Properties: map[string]*SchemaRule{
					"resource_fee":     {Type: "number", Custom: validateNonNegativeNumber},
					"disk_read_bytes":  {Type: "number", Custom: validateNonNegativeNumber},
					"write_bytes":      {Type: "number", Custom: validateNonNegativeNumber},
					"instructions":     {Type: "number", Custom: validateNonNegativeNumber},
					"read_only":        {Type: "array", Items: &SchemaRule{Type: "any"}},
					"read_write":       {Type: "array", Items: &SchemaRule{Type: "any"}},
					"archived_entries": {Type: "array", Items: &SchemaRule{Type: "integer", Custom: validateNonNegativeNumber}},
				},
			},
			"type": {
				Type: "string",
				Enum: []any{"v1", "v0", "fee_bump"},
			},
			"fee_bump": {
				Type:            "object",
				DisallowUnknown: true,
				Aliases: map[string]string{
					"feeSource": "fee_source",
					"maxFee":    "max_fee",
				},
				Properties: map[string]*SchemaRule{
					"fee_source": {Type: "string", Required: true, Custom: validateAccountAddress},
					"max_fee":    {Type: "number", Required: true, Custom: validateNonNegativeNumber},
					"inner_tx":   {Type: "any"},
				},
			},
		},
	}
}

// OperationSpecSchema returns a schema that validates individual operations.
func OperationSpecSchema() *SchemaRule {
	return &SchemaRule{
		Type:            "object",
		DisallowUnknown: false,
		Aliases: map[string]string{
			"sourceAccount":      "source_account",
			"source":             "source_account",
			"startingBalance":    "starting_balance",
			"destAsset":          "dest_asset",
			"sendAsset":          "send_asset",
			"destMin":            "dest_min",
			"destAmount":         "dest_amount",
			"sendMax":            "send_max",
			"sendAmount":         "send_amount",
			"buyAmount":          "buy_amount",
			"offerId":            "offer_id",
			"dataName":           "data_name",
			"dataValue":          "data_value",
			"name":               "data_name",
			"value":              "data_value",
			"inflationDest":      "inflation_dest",
			"setFlags":           "set_flags",
			"clearFlags":         "clear_flags",
			"masterWeight":       "master_weight",
			"lowThreshold":       "low_threshold",
			"medThreshold":       "med_threshold",
			"highThreshold":      "high_threshold",
			"homeDomain":         "home_domain",
			"functionName":       "function_name",
			"contractId":         "contract_id",
			"balanceId":          "balance_id",
			"claimableBalanceId": "balance_id",
			"sponsoredId":        "sponsored_id",
			"assetCode":          "asset_code",
			"ledgerKey":          "ledger_key",
			"from":               "from",
		},
		Properties: map[string]*SchemaRule{
			"type": {
				Type:     "string",
				Required: true,
			},
			"source_account": {
				Type:   "string",
				Custom: validateAccountAddress,
			},
		},
		Custom: validateOperationDetails,
	}
}

func validateOperationDetails(val any, path string) error {
	m, ok := val.(map[string]any)
	if !ok {
		return nil
	}
	typ, ok := m["type"].(string)
	if !ok {
		return nil
	}
	typ = strings.ToLower(strings.TrimSpace(typ))

	requireField := func(field string, aliases ...string) error {
		if _, ok := m[field]; ok {
			return nil
		}
		for _, alias := range aliases {
			if _, ok := m[alias]; ok {
				return nil
			}
		}
		return newValidationFieldError(joinPath(path, field), "", nil, "required field is missing or null")
	}

	switch typ {
	case "payment":
		if err := requireField("destination"); err != nil {
			return err
		}
		if err := requireField("amount"); err != nil {
			return err
		}
		amtVal := m["amount"]
		if n, err := CoerceAmount(amtVal); err != nil || n <= 0 {
			return newValidationFieldError(joinPath(path, "amount"), "positive decimal string", amtVal, "")
		}
		if asset, ok := m["asset"]; ok && asset != nil {
			if _, err := CoerceAsset(asset); err != nil {
				return fmt.Errorf("payment asset: %w", err)
			}
		}
	case "create_account":
		if err := requireField("destination"); err != nil {
			return err
		}
		if err := requireField("starting_balance", "startingBalance"); err != nil {
			return err
		}
	case "change_trust":
		if err := requireField("line", "asset"); err != nil {
			return err
		}
		if err := validateChangeTrustLine(firstPresent(m, "line", "asset"), joinPath(path, "line")); err != nil {
			return err
		}
		if lim, exists := m["limit"]; exists && lim != nil {
			if err := validateNonNegativeAmount(lim, joinPath(path, "limit")); err != nil {
				return err
			}
		}
	case "manage_data":
		if err := requireField("data_name", "dataName", "name"); err != nil {
			return err
		}
		nameVal := firstPresent(m, "data_name", "dataName", "name")
		nameStr, ok := nameVal.(string)
		if !ok {
			return fmt.Errorf("manage_data 'name' must be a string, got %T", nameVal)
		}
		if err := ValidateDataName(nameStr); err != nil {
			return err
		}
	case "bump_sequence":
		if err := requireField("bump_to", "bumpTo"); err != nil {
			return err
		}
	case "account_merge":
		if err := requireField("destination"); err != nil {
			return err
		}
	case "manage_buy_offer":
		if err := requireField("selling"); err != nil {
			return err
		}
		if err := requireField("buying"); err != nil {
			return err
		}
		if err := requireField("buy_amount", "buyAmount"); err != nil {
			return err
		}
		if err := validateNonNegativeAmount(firstPresent(m, "buy_amount", "buyAmount"), joinPath(path, "buy_amount")); err != nil {
			return err
		}
		if err := requireField("price"); err != nil {
			return err
		}
		priceVal := m["price"]
		if priceVal == nil {
			return fmt.Errorf("manage_buy_offer operation requires 'price'")
		}
		if _, err := ParsePriceFraction(priceVal); err != nil {
			return err
		}
	case "manage_sell_offer":
		if err := requireField("selling"); err != nil {
			return err
		}
		if err := requireField("buying"); err != nil {
			return err
		}
		if err := requireField("amount"); err != nil {
			return err
		}
		if err := validateNonNegativeAmount(m["amount"], joinPath(path, "amount")); err != nil {
			return err
		}
		if err := requireField("price"); err != nil {
			return err
		}
		priceVal := m["price"]
		if priceVal == nil {
			return fmt.Errorf("manage_sell_offer operation requires 'price'")
		}
		if _, err := ParsePriceFraction(priceVal); err != nil {
			return err
		}
	case "create_passive_sell_offer":
		if err := requireField("selling"); err != nil {
			return err
		}
		if err := requireField("buying"); err != nil {
			return err
		}
		if err := requireField("amount"); err != nil {
			return err
		}
		if err := validatePositiveAmount(m["amount"], joinPath(path, "amount")); err != nil {
			return err
		}
		if err := requireField("price"); err != nil {
			return err
		}
		priceVal := m["price"]
		if priceVal == nil {
			return fmt.Errorf("create_passive_sell_offer operation requires 'price'")
		}
		if _, err := ParsePriceFraction(priceVal); err != nil {
			return err
		}
	case "path_payment_strict_receive":
		for _, pair := range [][2]string{
			{"destination"}, {"send_asset", "sendAsset"}, {"send_max", "sendMax"},
			{"dest_asset", "destAsset"}, {"dest_amount", "destAmount"},
		} {
			if err := requireField(pair[0], pair[1:]...); err != nil {
				return err
			}
		}
		if err := validatePositiveAmount(firstPresent(m, "send_max", "sendMax"), joinPath(path, "send_max")); err != nil {
			return err
		}
		if err := validatePositiveAmount(firstPresent(m, "dest_amount", "destAmount"), joinPath(path, "dest_amount")); err != nil {
			return err
		}
		for _, pair := range [][2]string{{"send_asset", "sendAsset"}, {"dest_asset", "destAsset"}} {
			if _, err := CoerceAsset(firstPresent(m, pair[0], pair[1])); err != nil {
				return fmt.Errorf("%s: %w", pair[0], err)
			}
		}
	case "path_payment_strict_send":
		for _, pair := range [][2]string{
			{"destination"}, {"send_asset", "sendAsset"}, {"send_amount", "sendAmount"},
			{"dest_asset", "destAsset"}, {"dest_min", "destMin"},
		} {
			if err := requireField(pair[0], pair[1:]...); err != nil {
				return err
			}
		}
		if err := validatePositiveAmount(firstPresent(m, "send_amount", "sendAmount"), joinPath(path, "send_amount")); err != nil {
			return err
		}
		if err := validatePositiveAmount(firstPresent(m, "dest_min", "destMin"), joinPath(path, "dest_min")); err != nil {
			return err
		}
		for _, pair := range [][2]string{{"send_asset", "sendAsset"}, {"dest_asset", "destAsset"}} {
			if _, err := CoerceAsset(firstPresent(m, pair[0], pair[1])); err != nil {
				return fmt.Errorf("%s: %w", pair[0], err)
			}
		}
	case "allow_trust":
		if err := requireField("trustor"); err != nil {
			return err
		}
		if err := requireField("asset", "asset_code", "assetCode"); err != nil {
			return err
		}
		if err := requireField("authorize"); err != nil {
			return err
		}
		if _, err := buildAllowTrustAssetCode(firstPresent(m, "asset", "asset_code", "assetCode")); err != nil {
			return err
		}
		if _, err := parseAllowTrustAuthorize(m["authorize"]); err != nil {
			return err
		}
	case "inflation":
		// no required fields
	case "claim_claimable_balance":
		if err := requireField("balance_id", "balanceId", "claimable_balance_id", "claimableBalanceId"); err != nil {
			return err
		}
		if _, err := parseClaimableBalanceIdentifier(firstPresent(m, "balance_id", "balanceId", "claimable_balance_id", "claimableBalanceId")); err != nil {
			return err
		}
	case "begin_sponsoring_future_reserves":
		if err := requireField("sponsored_id", "sponsoredId"); err != nil {
			return err
		}
		if err := validateAccountAddress(firstPresent(m, "sponsored_id", "sponsoredId"), joinPath(path, "sponsored_id")); err != nil {
			return err
		}
	case "end_sponsoring_future_reserves":
		// no required fields
	case "revoke_sponsorship":
		if _, hasKey := m["ledger_key"]; !hasKey {
			if _, hasSigner := m["signer"]; !hasSigner {
				return newValidationFieldError(joinPath(path, "ledger_key"), "", nil, "revoke_sponsorship requires 'ledger_key' or 'signer'")
			}
		}
		if v, ok := m["ledger_key"]; ok && v != nil {
			if _, err := parseLedgerKeyInput(v); err != nil {
				return err
			}
		}
		if v, ok := m["signer"]; ok && v != nil {
			if _, err := buildRevokeSponsorshipOp(nil, v); err != nil {
				return err
			}
		}
	case "clawback":
		if err := requireField("asset"); err != nil {
			return err
		}
		if err := requireField("from"); err != nil {
			return err
		}
		if err := requireField("amount"); err != nil {
			return err
		}
		if _, err := CoerceAsset(m["asset"]); err != nil {
			return fmt.Errorf("clawback asset: %w", err)
		}
		if err := validatePositiveAmount(m["amount"], joinPath(path, "amount")); err != nil {
			return err
		}
	case "clawback_claimable_balance":
		if err := requireField("balance_id", "balanceId", "claimable_balance_id", "claimableBalanceId"); err != nil {
			return err
		}
		if _, err := parseClaimableBalanceIdentifier(firstPresent(m, "balance_id", "balanceId", "claimable_balance_id", "claimableBalanceId")); err != nil {
			return err
		}
	case "set_options":
		if inf := firstPresent(m, "inflation_dest", "inflationDest"); inf != nil {
			if err := validateAccountAddress(inf, joinPath(path, "inflation_dest")); err != nil {
				return err
			}
		}
		for _, pair := range [][2]string{
			{"master_weight", "masterWeight"},
			{"low_threshold", "lowThreshold"},
			{"med_threshold", "medThreshold"},
			{"high_threshold", "highThreshold"},
		} {
			if v := firstPresent(m, pair[0], pair[1]); v != nil {
				if err := ValidateThresholdRange(v, joinPath(path, pair[0])); err != nil {
					return err
				}
			}
		}
		if hd := firstPresent(m, "home_domain", "homeDomain"); hd != nil {
			s, ok := hd.(string)
			if !ok {
				return fmt.Errorf("home_domain must be string, got %T", hd)
			}
			if len(s) > 32 {
				return fmt.Errorf("home_domain exceeds 32 bytes (%d)", len(s))
			}
		}
		if sig, ok := m["signer"]; ok && sig != nil {
			if _, err := ParseSigner(sig); err != nil {
				return err
			}
		}
	case "set_trust_line_flags":
		if err := requireField("trustor"); err != nil {
			return err
		}
		if err := requireField("asset"); err != nil {
			return err
		}
		if _, err := CoerceAsset(m["asset"]); err != nil {
			return fmt.Errorf("set_trust_line_flags asset: %w", err)
		}
		if _, ok := m["set_flags"]; !ok {
			if _, ok := m["clear_flags"]; !ok {
				if _, ok := m["setFlags"]; !ok {
					if _, ok := m["clearFlags"]; !ok {
						return fmt.Errorf("set_trust_line_flags operation requires 'set_flags' or 'clear_flags'")
					}
				}
			}
		}
		for _, pair := range [][2]string{{"set_flags", "setFlags"}, {"clear_flags", "clearFlags"}} {
			if v := firstPresent(m, pair[0], pair[1]); v != nil {
				if _, err := ParseTrustLineFlags(v); err != nil {
					return err
				}
			}
		}
	case "extend_footprint_ttl":
		if _, ok := m["extend_to"]; !ok {
			if _, ok := m["extendTo"]; !ok {
				return fmt.Errorf("extend_footprint_ttl operation requires 'extend_to'")
			}
		}
	case "restore_footprint":
		// no required fields
	case "invoke_host_function":
		// Can have invoke_contract, create_contract, or upload_wasm
	case "invoke_contract":
		if err := requireField("contract", "contract_id"); err != nil {
			return err
		}
		if err := requireField("function", "function_name"); err != nil {
			return err
		}
	}
	return nil
}

// StrictScValSpecSchema returns a validation rule for ScVal JSON literals.
func StrictScValSpecSchema() *SchemaRule {
	return &SchemaRule{
		Type: "any",
		Custom: func(val any, path string) error {
			if val == nil {
				return nil
			}
			m, ok := val.(map[string]any)
			if !ok {
				// Primitive literal (bool, number, string, array)
				return nil
			}
			// Tagged object
			if typVal, ok := m["type"]; ok {
				typStr, ok := typVal.(string)
				if !ok {
					return fmt.Errorf("expected string for 'type' discriminant in ScVal, got %T", typVal)
				}
				typLower := strings.ToLower(typStr)
				switch typLower {
				case "bool", "void", "u32", "i32", "u64", "i64", "timepoint", "duration",
					"u128", "i128", "u256", "i256", "bytes", "string", "symbol", "vec", "map", "address", "contract_instance", "error":
					// valid
				default:
					return fmt.Errorf("unsupported ScVal type %q", typStr)
				}
			}
			return nil
		},
	}
}

// ValidateNonNegativeAmount verifies an amount is >= 0.
func validateNonNegativeAmount(v any, path string) error {
	n, err := CoerceAmount(v)
	if err != nil {
		return err
	}
	if n < 0 {
		return fmt.Errorf("amount %d must be greater than or equal to 0", n)
	}
	return nil
}

// ChangeTrustOpSchema returns the validation schema for ChangeTrust operations.
func changeTrustOpSchema() *SchemaRule {
	return &SchemaRule{
		Type: "object",
		Aliases: map[string]string{
			"sourceAccount": "source_account",
			"source":        "source_account",
		},
		Properties: map[string]*SchemaRule{
			"type": {
				Type:     "string",
				Required: true,
				Enum:     []any{"change_trust"},
			},
			"source_account": {
				Type:   "string",
				Custom: validateAccountAddress,
			},
			"line": {
				Type:   "any",
				Custom: validateChangeTrustLine,
			},
			"asset": {
				Type:   "any",
				Custom: validateChangeTrustLine,
			},
			"limit": {
				Type:   "any",
				Custom: validateNonNegativeAmount,
			},
		},
		Custom: func(val any, path string) error {
			m, ok := val.(map[string]any)
			if !ok {
				return nil
			}
			if m["line"] == nil && m["asset"] == nil {
				return fmt.Errorf("change_trust operation requires 'line' or 'asset'")
			}
			return nil
		},
	}
}

// ValidateChangeTrustLine validates an asset or liquidity pool share specification for ChangeTrust.
func validateChangeTrustLine(v any, path string) error {
	if v == nil {
		return fmt.Errorf("change_trust line/asset cannot be nil")
	}
	if _, err := CoerceChangeTrustAsset(v); err != nil {
		return err
	}
	return nil
}

// ParsePriceFraction parses a fraction string ("3/2"), decimal string ("1.5"),
// float, integer, or {n, d} object into a canonical xdr.Price.
func ParsePriceFraction(v any) (xdr.Price, error) {
	var zero xdr.Price
	if v == nil {
		return zero, fmt.Errorf("%w: cannot coerce nil to Price", ErrCoercionFailed)
	}

	switch val := v.(type) {
	case xdr.Price:
		if val.N <= 0 || val.D <= 0 {
			return zero, fmt.Errorf("%w: price numerator and denominator must be positive, got %d/%d", ErrCoercionFailed, val.N, val.D)
		}
		return canonicalPrice(int64(val.N), int64(val.D))
	case *xdr.Price:
		if val == nil {
			return zero, fmt.Errorf("%w: nil *xdr.Price", ErrCoercionFailed)
		}
		return ParsePriceFraction(*val)
	case json.Number:
		return ParsePriceFraction(string(val))
	case string:
		s := cleanNumberString(val)
		if s == "" {
			return zero, fmt.Errorf("%w: empty price string", ErrCoercionFailed)
		}
		if strings.Contains(s, "/") {
			parts := strings.Split(s, "/")
			if len(parts) != 2 {
				return zero, fmt.Errorf("%w: invalid price fraction %q", ErrCoercionFailed, val)
			}
			n, err1 := CoerceInt64(parts[0])
			d, err2 := CoerceInt64(parts[1])
			if err1 != nil || err2 != nil {
				return zero, fmt.Errorf("%w: invalid price fraction %q", ErrCoercionFailed, val)
			}
			if d == 0 {
				return zero, fmt.Errorf("%w: division by zero in price", ErrCoercionFailed)
			}
			return canonicalPrice(n, d)
		}
		if p, ok, err := decimalStringToPrice(s); ok {
			return p, err
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return zero, fmt.Errorf("%w: invalid price string %q: %w", ErrCoercionFailed, val, err)
		}
		return floatToCanonicalPrice(f)
	case float32:
		return floatToCanonicalPrice(float64(val))
	case float64:
		return floatToCanonicalPrice(val)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		n, err := CoerceInt64(val)
		if err != nil {
			return zero, err
		}
		return canonicalPrice(n, 1)
	case map[string]any:
		nVal, ok1 := val["n"]
		dVal, ok2 := val["d"]
		if !ok1 || !ok2 {
			nVal, ok1 = val["numerator"]
			dVal, ok2 = val["denominator"]
		}
		if !ok1 || !ok2 {
			return zero, fmt.Errorf("%w: missing numerator/n or denominator/d in price map", ErrCoercionFailed)
		}
		n, err1 := CoerceInt64(nVal)
		d, err2 := CoerceInt64(dVal)
		if err1 != nil || err2 != nil {
			return zero, fmt.Errorf("%w: invalid numerator or denominator in price", ErrCoercionFailed)
		}
		if d == 0 {
			return zero, fmt.Errorf("%w: denominator cannot be zero", ErrCoercionFailed)
		}
		return canonicalPrice(n, d)
	default:
		return zero, fmt.Errorf("%w: unsupported type %T for Price", ErrCoercionFailed, v)
	}
}

func decimalStringToPrice(s string) (xdr.Price, bool, error) {
	if strings.ContainsAny(s, "eE") {
		return xdr.Price{}, false, nil
	}
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return xdr.Price{}, true, fmt.Errorf("%w: invalid decimal price %q", ErrCoercionFailed, s)
	}
	if len(parts) == 1 {
		if n, err := CoerceInt64(parts[0]); err == nil {
			p, err := canonicalPrice(n, 1)
			return p, true, err
		}
		return xdr.Price{}, false, nil
	}
	intPart := parts[0]
	fracPart := strings.TrimRight(parts[1], "0")
	if intPart == "" {
		intPart = "0"
	}
	if strings.HasPrefix(intPart, "-") {
		return xdr.Price{}, true, fmt.Errorf("%w: price must be positive, got %q", ErrCoercionFailed, s)
	}
	intPart = strings.TrimPrefix(intPart, "+")
	if fracPart == "" {
		if n, err := CoerceInt64(intPart); err == nil {
			p, err := canonicalPrice(n, 1)
			return p, true, err
		}
		return xdr.Price{}, false, nil
	}
	digits := intPart + fracPart
	numBig, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return xdr.Price{}, false, nil
	}
	if numBig.Sign() <= 0 {
		return xdr.Price{}, true, fmt.Errorf("%w: price must be positive, got %q", ErrCoercionFailed, s)
	}
	denBig := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(len(fracPart))), nil)
	g := new(big.Int).GCD(nil, nil, numBig, denBig)
	numBig.Div(numBig, g)
	denBig.Div(denBig, g)
	max32 := big.NewInt(math.MaxInt32)
	if numBig.Cmp(max32) <= 0 && denBig.Cmp(max32) <= 0 {
		return xdr.Price{N: xdr.Int32(numBig.Int64()), D: xdr.Int32(denBig.Int64())}, true, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return xdr.Price{}, true, fmt.Errorf("%w: invalid decimal price %q: %w", ErrCoercionFailed, s, err)
	}
	p, err := floatToCanonicalPrice(f)
	return p, true, err
}

func canonicalPrice(n, d int64) (xdr.Price, error) {
	if d == 0 {
		return xdr.Price{}, fmt.Errorf("%w: division by zero in price", ErrCoercionFailed)
	}
	if d < 0 {
		n = -n
		d = -d
	}
	if n <= 0 {
		return xdr.Price{}, fmt.Errorf("%w: price must be positive, got %d/%d", ErrCoercionFailed, n, d)
	}
	g := gcdInt64(n, d)
	n /= g
	d /= g
	if n > math.MaxInt32 || d > math.MaxInt32 {
		return xdr.Price{}, fmt.Errorf("%w: price %d/%d exceeds int32 bounds", ErrCoercionFailed, n, d)
	}
	return xdr.Price{N: xdr.Int32(n), D: xdr.Int32(d)}, nil
}

func floatToCanonicalPrice(f float64) (xdr.Price, error) {
	if f <= 0 || math.IsNaN(f) || math.IsInf(f, 0) {
		return xdr.Price{}, fmt.Errorf("%w: price must be a positive finite number, got %v", ErrCoercionFailed, f)
	}
	d := int64(1)
	for d <= 1000000 {
		n := math.Round(f * float64(d))
		if n > 0 && math.Abs(n/float64(d)-f) < 1e-9 && n <= math.MaxInt32 {
			return canonicalPrice(int64(n), d)
		}
		d *= 10
	}
	n := int64(math.Round(f * 1000000))
	if n <= 0 {
		return xdr.Price{}, fmt.Errorf("%w: price underflows int32 representation: %v", ErrCoercionFailed, f)
	}
	return canonicalPrice(n, 1000000)
}

func gcdInt64(a, b int64) int64 {
	if a < 0 {
		a = -a
	}
	if b < 0 {
		b = -b
	}
	for b != 0 {
		a, b = b, a%b
	}
	if a == 0 {
		return 1
	}
	return a
}

func hasAnyKey(m map[string]any, keys ...string) (any, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v, true
		}
	}
	return nil, false
}
