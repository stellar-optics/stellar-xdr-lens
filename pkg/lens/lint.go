package lens

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// Static analysis for transaction envelopes.
//
// Lint runs entirely offline: it inspects the decoded envelope and reports
// conditions that would make Stellar Core reject the transaction before it
// ever reaches a ledger, or that indicate a likely authoring mistake. It does
// not simulate execution, so a clean result means "no known antipattern was
// found", not "this transaction will succeed".
//
// Rules are deliberately small, independent functions registered in one slice
// so that adding a check never requires touching the others. The engine itself
// only orders and returns their findings.

// DefaultBaseFee is the network base fee in stroops (one stroop is 1e-7 XLM).
// Stellar Core requires fee >= op_count * base_fee.
const DefaultBaseFee uint64 = 100

// DefaultAuthEntryTTLThreshold is the minimum number of ledgers between the
// transaction's ledger hint and a Soroban auth entry's expiration ledger.
// A smaller gap warns that a few ledgers of inclusion delay will expire the
// authorization and make the transaction fail.
const DefaultAuthEntryTTLThreshold uint32 = 10

// LintSeverity classifies a finding.
type LintSeverity string

const (
	// LintError marks a condition that will make the transaction invalid.
	LintError LintSeverity = "ERROR"
	// LintWarning marks a suspicious condition that may still be valid.
	LintWarning LintSeverity = "WARN"
)

// LintIssue is one finding produced by the linter.
type LintIssue struct {
	// Rule is the stable identifier of the rule that produced the finding.
	Rule string `json:"rule"`
	// Severity is ERROR or WARN.
	Severity LintSeverity `json:"severity"`
	// Path locates the finding within the envelope, using the same dotted
	// notation as the decoder and differ (e.g. "V1.Tx.Operations[0]").
	Path string `json:"path"`
	// Line is a 1-based position in the decoded transaction: 1 for
	// transaction-level findings, or the 1-based operation index for
	// findings attached to an operation.
	Line int `json:"line"`
	// Message is the plain-language description of the problem.
	Message string `json:"message"`
	// Hint is the remediation advice.
	Hint string `json:"hint"`
}

// String renders the issue as a single line, matching the CLI layout.
func (i LintIssue) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "line %d: %s %s", i.Line, i.Severity, i.Rule)
	if i.Path != "" {
		fmt.Fprintf(&b, " (%s)", i.Path)
	}
	fmt.Fprintf(&b, ": %s", i.Message)
	if i.Hint != "" {
		fmt.Fprintf(&b, " — %s", i.Hint)
	}
	return b.String()
}

// LintRule is one named static check.
type LintRule struct {
	// Name is the stable identifier used in LintIssue.Rule.
	Name string
	// Description explains what the rule detects.
	Description string
	// Check inspects an envelope and returns zero or more findings.
	Check func(env *xdr.TransactionEnvelope) []LintIssue
	// CheckWithConfig optionally inspects an envelope with configuration such
	// as a custom base fee. When set it is used instead of Check.
	CheckWithConfig func(env *xdr.TransactionEnvelope, cfg LintConfig) []LintIssue
}

// LintConfig controls which lint rules run and how they report findings.
type LintConfig struct {
	// BaseFee is the minimum fee per operation in stroops. Zero selects
	// DefaultBaseFee.
	BaseFee uint64
	// AuthEntryTTLThreshold is the minimum acceptable gap, in ledgers,
	// between the current-ledger hint and SignatureExpirationLedger.
	AuthEntryTTLThreshold uint32
	// Rules limits the run to the named rules. An empty list runs every
	// registered rule.
	Rules []string
	// DisableRules skips the named rules after Rules selection.
	DisableRules []string
	// SeverityOverrides replaces the severity of findings for a rule. Keys
	// are rule names and values are LintError or LintWarning.
	SeverityOverrides map[string]LintSeverity
}

// LintOptions is an alias for backward compatibility.
type lintOptions = LintConfig

// Validate checks that the configuration names only registered rules and
// uses valid severity values. It returns ErrInvalidArgument on any mistake.
func (cfg LintConfig) Validate() error {
	known := make(map[string]bool)
	for _, rule := range LintRules() {
		known[rule.Name] = true
	}
	checkName := func(listName, name string) error {
		if !known[name] {
			return fmt.Errorf("%w: unknown lint rule %q in %s", ErrInvalidArgument, name, listName)
		}
		return nil
	}
	for _, name := range cfg.Rules {
		if err := checkName("Rules", name); err != nil {
			return err
		}
	}
	for _, name := range cfg.DisableRules {
		if err := checkName("DisableRules", name); err != nil {
			return err
		}
	}
	for name, severity := range cfg.SeverityOverrides {
		if err := checkName("SeverityOverrides", name); err != nil {
			return err
		}
		if severity != LintError && severity != LintWarning {
			return fmt.Errorf("%w: invalid severity %q for rule %q; use ERROR or WARN", ErrInvalidArgument, severity, name)
		}
	}
	return nil
}

// normalize returns a copy of cfg with defaults applied.
func (cfg LintConfig) normalize() LintConfig {
	if cfg.BaseFee == 0 {
		cfg.BaseFee = DefaultBaseFee
	}
	if cfg.AuthEntryTTLThreshold == 0 {
		cfg.AuthEntryTTLThreshold = DefaultAuthEntryTTLThreshold
	}
	return cfg
}

// HasErrors reports whether any finding is an error.
func hasLintErrors(issues []LintIssue) bool {
	for _, issue := range issues {
		if issue.Severity == LintError {
			return true
		}
	}
	return false
}

// lintRulesMu guards lintRules for concurrent registration and linting.
var lintRulesMu sync.RWMutex

// lintRules is the rule registry. Order defines the tie-break order of
// findings that share a line, so output stays deterministic.
var lintRules = []LintRule{
	{
		Name:        "invalid-envelope",
		Description: "the envelope is nil or has no populated variant",
		Check:       lintInvalidEnvelope,
	},
	{
		Name:        "zero-fee-bid",
		Description: "the transaction bids a zero fee",
		Check:       lintZeroFeeBid,
	},
	{
		Name:            "fee-below-minimum",
		Description:     "the fee bid is below the minimum inclusion fee (base fee times operation count, plus the Soroban resource fee when present)",
		Check:           lintFeeSufficiency,
		CheckWithConfig: lintFeeSufficiencyWithConfig,
	},
	{
		Name:        "resource-fee-exceeds-fee",
		Description: "the Soroban resource fee is larger than the transaction fee",
		Check:       lintResourceFeeExceedsFee,
	},
	{
		Name:        "fee-bump-fee-too-low",
		Description: "the fee-bump fee does not cover the inner operation and resource fee requirements under CAP-15",
		Check:       lintFeeBumpMinimum,
	},
	{
		Name:        "footprint-key-conflict",
		Description: "a LedgerKey appears in both the read-only and read-write footprint sets",
		Check:       lintFootprintKeyConflict,
	},
	{
		Name:        "footprint-duplicate-key",
		Description: "a LedgerKey appears more than once within one footprint set",
		Check:       lintFootprintDuplicateKey,
	},
	{
		Name:        "footprint-contract-instance-missing",
		Description: "an invoke_contract target is missing its contract-instance LedgerKey",
		Check:       lintFootprintContractInstanceMissing,
	},
	{
		Name:        "missing-signatures",
		Description: "the envelope carries no signatures",
		Check:       lintMissingSignatures,
	},
	{
		Name:        "inverted-timebounds",
		Description: "a time or ledger bound has max before min",
		Check:       lintInvertedBounds,
	},
	{
		Name:        "unreachable-operation",
		Description: "an operation follows an account merge",
		Check:       lintUnreachableOperations,
	},
	{
		Name:            "auth-entry-ttl-too-tight",
		Description:     "a Soroban auth entry expires too soon after the transaction's ledger hint",
		Check:           lintAuthEntryTTL,
		CheckWithConfig: lintAuthEntryTTLWithOptions,
	},
	{
		Name:        "setopt-lockout-risk",
		Description: "a SetOptions operation may remove every way to sign for the account",
		Check:       lintSetOptionsLockout,
	},
	{
		Name:        "redundant-operation",
		Description: "a path payment converts an asset to itself, or an operation repeats the one before it",
		Check:       lintRedundantOperations,
	},
	{
		Name:        "duplicate-trustline-limit",
		Description: "a ChangeTrust operation sets the same trustline to the same limit as an earlier operation in the transaction",
		Check:       lintDuplicateTrustlineLimit,
	},
	{
		Name:        "empty-path-cross-asset",
		Description: "a path payment with an empty intermediary path sends and receives different assets",
		Check:       lintEmptyPathCrossAsset,
	},
	{
		Name:        "duplicate-source-hint",
		Description: "multiple operations have the same explicit source account override",
		Check:       lintDuplicateSourceHint,
	},
	{
		Name:        "timebounds-unbounded",
		Description: "the transaction has no upper time bound and remains valid indefinitely",
		Check:       lintTimeBoundsUnbounded,
	},
	{
		Name:        "timebounds-expired",
		Description: "the transaction's upper time bound is in the past",
		Check:       lintTimeBoundsExpired,
	},
	{
		Name:        "numeric-memo-text",
		Description: "the memo is text that parses as a uint64, which looks like a memo ID",
		Check:       lintNumericMemoText,
	},
}

// LintRules returns a copy of the registered rules, for documentation,
// introspection and tests.
func LintRules() []LintRule {
	lintRulesMu.RLock()
	defer lintRulesMu.RUnlock()
	rules := make([]LintRule, len(lintRules))
	copy(rules, lintRules)
	return rules
}

// RegisterLintRule adds a rule to the registry. It is intended for init-time
// extension, like the enricher registry, and panics on an empty or duplicate
// name so a wiring mistake fails loudly at startup rather than silently.
func registerLintRule(rule LintRule) {
	if rule.Name == "" {
		panic("lens: RegisterLintRule called with an empty name")
	}
	if rule.Check == nil {
		panic("lens: RegisterLintRule called with a nil Check for " + rule.Name)
	}
	lintRulesMu.Lock()
	defer lintRulesMu.Unlock()
	for _, existing := range lintRules {
		if existing.Name == rule.Name {
			panic("lens: duplicate lint rule " + rule.Name)
		}
	}
	lintRules = append(lintRules, rule)
}

// LintEnvelope runs the registered rules against env and returns the findings
// in deterministic order: by line, then severity, then rule name. An optional
// LintConfig selects rules, overrides severity and sets the base fee; calls
// without a config keep the defaults.
func internalLintEnvelope(env *xdr.TransactionEnvelope, configs ...LintConfig) []LintIssue {
	cfg := LintConfig{}
	if len(configs) > 0 {
		cfg = configs[0]
	}
	return LintEnvelopeWithConfig(env, cfg)
}

// LintEnvelopeWithOptions is the backward-compatible form.
func lintEnvelopeWithOptions(env *xdr.TransactionEnvelope, opts lintOptions) []LintIssue {
	return LintEnvelopeWithConfig(env, opts)
}

// LintEnvelopeWithConfig is the explicit form of LintEnvelope that takes a
// LintConfig. Unknown rule names are ignored so a library caller and a CLI
// caller see the same findings; use LintConfig.Validate to reject typos.
func LintEnvelopeWithConfig(env *xdr.TransactionEnvelope, cfg LintConfig) []LintIssue {
	cfg = cfg.normalize()

	enabled := make(map[string]bool, len(cfg.Rules))
	for _, name := range cfg.Rules {
		enabled[name] = true
	}
	disabled := make(map[string]bool, len(cfg.DisableRules))
	for _, name := range cfg.DisableRules {
		disabled[name] = true
	}

	lintRulesMu.RLock()
	rules := make([]LintRule, len(lintRules))
	copy(rules, lintRules)
	lintRulesMu.RUnlock()

	var issues []LintIssue
	for _, rule := range rules {
		if len(enabled) > 0 && !enabled[rule.Name] {
			continue
		}
		if disabled[rule.Name] {
			continue
		}
		var found []LintIssue
		if rule.CheckWithConfig != nil {
			found = rule.CheckWithConfig(env, cfg)
		} else if rule.Check != nil {
			found = rule.Check(env)
		}
		if overridden, ok := cfg.SeverityOverrides[rule.Name]; ok {
			for i := range found {
				found[i].Severity = overridden
			}
		}
		issues = append(issues, found...)
	}
	sort.SliceStable(issues, func(i, j int) bool {
		if issues[i].Line != issues[j].Line {
			return issues[i].Line < issues[j].Line
		}
		if issues[i].Severity != issues[j].Severity {
			return issues[i].Severity < issues[j].Severity
		}
		return issues[i].Rule < issues[j].Rule
	})
	return issues
}

// envelopeVariant identifies the populated arm of a TransactionEnvelope union.
type envelopeVariant string

const (
	variantInvalid envelopeVariant = ""
	variantV0      envelopeVariant = "V0"
	variantV1      envelopeVariant = "V1"
	variantFeeBump envelopeVariant = "FeeBump"
)

// variant reports which arm of the envelope union is populated. It checks the
// pointer rather than trusting Type, so a half-built value cannot cause a nil
// dereference below.
func envelopeArm(env *xdr.TransactionEnvelope) envelopeVariant {
	if env == nil {
		return variantInvalid
	}
	switch {
	case env.V1 != nil:
		return variantV1
	case env.FeeBump != nil && env.FeeBump.Tx.InnerTx.V1 != nil:
		return variantFeeBump
	case env.V0 != nil:
		return variantV0
	default:
		return variantInvalid
	}
}

func lintInvalidEnvelope(env *xdr.TransactionEnvelope) []LintIssue {
	if envelopeArm(env) != variantInvalid {
		return nil
	}
	return []LintIssue{{
		Rule:     "invalid-envelope",
		Severity: LintError,
		Line:     1,
		Message:  "the envelope has no populated transaction variant",
		Hint:     "decode the payload with `lens decode --type TransactionEnvelope` to see which union arm is missing",
	}}
}

// feePath returns the path of the effective (inner for fee bumps) fee field.
func feePath(env *xdr.TransactionEnvelope) string {
	switch envelopeArm(env) {
	case variantV1:
		return "V1.Tx.Fee"
	case variantV0:
		return "V0.Tx.Fee"
	case variantFeeBump:
		return "FeeBump.Tx.InnerTx.V1.Tx.Fee"
	default:
		return ""
	}
}

// envelopeMemo returns the effective (inner for fee bumps) memo and its path.
func envelopeMemo(env *xdr.TransactionEnvelope) (xdr.Memo, string, bool) {
	switch envelopeArm(env) {
	case variantV1:
		return env.V1.Tx.Memo, "V1.Tx.Memo", true
	case variantV0:
		return env.V0.Tx.Memo, "V0.Tx.Memo", true
	case variantFeeBump:
		return env.FeeBump.Tx.InnerTx.V1.Tx.Memo, "FeeBump.Tx.InnerTx.V1.Tx.Memo", true
	default:
		return xdr.Memo{}, "", false
	}
}

// lintNumericMemoText flags a MemoText that is a pure decimal number fitting in
// a uint64. Exchanges route deposits by MemoId, so such a value is usually a
// memo ID set with the wrong memo type. Strings over 20 digits cannot fit and
// are left alone, as are hex-looking strings; leading zeros still count.
func lintNumericMemoText(env *xdr.TransactionEnvelope) []LintIssue {
	memo, path, ok := envelopeMemo(env)
	if !ok || memo.Type != xdr.MemoTypeMemoText || memo.Text == nil {
		return nil
	}
	text := *memo.Text
	if text == "" || strings.Trim(text, "0123456789") != "" {
		return nil
	}
	if _, err := strconv.ParseUint(text, 10, 64); err != nil {
		return nil
	}
	return []LintIssue{{
		Rule:     "numeric-memo-text",
		Severity: LintWarning,
		Path:     path,
		Line:     1,
		Message:  fmt.Sprintf("memo text %q looks like a memo ID; if this is for an exchange deposit, use MemoId instead", text),
		Hint:     "MemoText and MemoId are not interchangeable for routing; exchanges typically require MemoId",
	}}
}

func envelopeOperations(env *xdr.TransactionEnvelope) []xdr.Operation {
	switch envelopeArm(env) {
	case variantV1:
		return env.V1.Tx.Operations
	case variantV0:
		return env.V0.Tx.Operations
	case variantFeeBump:
		return env.FeeBump.Tx.InnerTx.V1.Tx.Operations
	default:
		return nil
	}
}

// envelopeFee returns the effective (inner for fee bumps) fee bid.
func envelopeFee(env *xdr.TransactionEnvelope) uint64 {
	switch envelopeArm(env) {
	case variantV1:
		return uint64(env.V1.Tx.Fee)
	case variantV0:
		return uint64(env.V0.Tx.Fee)
	case variantFeeBump:
		return uint64(env.FeeBump.Tx.InnerTx.V1.Tx.Fee)
	default:
		return 0
	}
}

// sorobanResourceFee returns the Soroban resource fee from a transaction
// extension. The bool is false for a classic transaction (Ext.V != 1); it is
// true for a Soroban transaction even when the resource fee is zero. A
// negative resource fee is invalid, so it is reported as zero rather than
// wrapping around to a huge uint64.
func sorobanResourceFee(ext xdr.TransactionExt) (uint64, bool) {
	if ext.V != 1 || ext.SorobanData == nil {
		return 0, false
	}
	if ext.SorobanData.ResourceFee < 0 {
		return 0, true
	}
	return uint64(ext.SorobanData.ResourceFee), true
}

// envelopeResourceFee returns the resource fee of the effective (inner for fee
// bumps) transaction, and whether that transaction is a Soroban transaction.
func envelopeResourceFee(env *xdr.TransactionEnvelope) (uint64, bool) {
	switch envelopeArm(env) {
	case variantV1:
		return sorobanResourceFee(env.V1.Tx.Ext)
	case variantV0:
		return 0, false
	case variantFeeBump:
		return sorobanResourceFee(env.FeeBump.Tx.InnerTx.V1.Tx.Ext)
	default:
		return 0, false
	}
}

func lintZeroFeeBid(env *xdr.TransactionEnvelope) []LintIssue {
	if envelopeArm(env) == variantInvalid {
		return nil
	}
	if envelopeFee(env) != 0 {
		return nil
	}
	hint := "Stellar Core rejects zero-fee transactions; set the fee to at least the number of operations times the base fee (100 stroops)"
	if resourceFee, isSoroban := envelopeResourceFee(env); isSoroban && resourceFee > 0 {
		hint = fmt.Sprintf(
			"Stellar Core rejects zero-fee transactions; for Soroban the fee must cover the resource fee (%d stroops) plus the number of operations times the base fee (%d stroops each)",
			resourceFee, DefaultBaseFee,
		)
	}
	return []LintIssue{{
		Rule:     "zero-fee-bid",
		Severity: LintError,
		Path:     feePath(env),
		Line:     1,
		Message:  "the transaction bids a zero fee",
		Hint:     hint,
	}}
}

// lintFeeSufficiency implements issue #325: the inclusion fee must be at
// least op_count * base fee. For a Soroban transaction the envelope fee is
// inclusion fee + ResourceFee, so the resource fee is removed before the
// comparison. Classic transactions are compared on the whole fee as before.
func lintFeeSufficiency(env *xdr.TransactionEnvelope) []LintIssue {
	return lintFeeSufficiencyWithBaseFee(env, DefaultBaseFee)
}

// lintFeeSufficiencyWithConfig applies the configured base fee.
func lintFeeSufficiencyWithConfig(env *xdr.TransactionEnvelope, cfg LintConfig) []LintIssue {
	return lintFeeSufficiencyWithBaseFee(env, cfg.BaseFee)
}

func lintFeeSufficiencyWithBaseFee(env *xdr.TransactionEnvelope, baseFee uint64) []LintIssue {
	if envelopeArm(env) == variantInvalid {
		return nil
	}
	ops := envelopeOperations(env)
	fee := envelopeFee(env)
	resourceFee, isSoroban := envelopeResourceFee(env)
	if fee == 0 {
		// The zero-fee rule already reports the strongest form of this
		// finding, so do not duplicate it here. For a Soroban envelope with
		// a resource fee, resource-fee-exceeds-fee reports the split.
		return nil
	}
	if isSoroban && resourceFee > fee {
		// Reported as an error by lintResourceFeeExceedsFee.
		return nil
	}
	minFee := uint64(len(ops)) * baseFee
	if isSoroban {
		inclusion := fee - resourceFee
		if inclusion >= minFee {
			return nil
		}
		return []LintIssue{{
			Rule:     "fee-below-minimum",
			Severity: LintWarning,
			Path:     feePath(env),
			Line:     1,
			Message: fmt.Sprintf(
				"fee %d = resource %d + inclusion %d; inclusion must be >= %d",
				fee, resourceFee, inclusion, minFee,
			),
			Hint: fmt.Sprintf(
				"set the fee to at least %d stroops (resource fee %d plus %d operation(s) times the %d stroop base fee)",
				resourceFee+minFee, resourceFee, len(ops), baseFee,
			),
		}}
	}
	if fee >= minFee {
		return nil
	}
	return []LintIssue{{
		Rule:     "fee-below-minimum",
		Severity: LintWarning,
		Path:     feePath(env),
		Line:     1,
		Message: fmt.Sprintf(
			"fee bid of %d stroops is below the minimum of %d stroops for %d operation(s) at the %d stroop base fee",
			fee, minFee, len(ops), baseFee,
		),
		Hint: fmt.Sprintf("set the fee to at least %d stroops (operation count times %d)", minFee, baseFee),
	}}
}

// lintResourceFeeExceedsFee reports a Soroban transaction whose resource fee
// is larger than its fee bid, which implies a negative inclusion fee. Stellar
// Core rejects such a transaction.
func lintResourceFeeExceedsFee(env *xdr.TransactionEnvelope) []LintIssue {
	if envelopeArm(env) == variantInvalid {
		return nil
	}
	resourceFee, isSoroban := envelopeResourceFee(env)
	if !isSoroban {
		return nil
	}
	fee := envelopeFee(env)
	if resourceFee <= fee {
		return nil
	}
	inclusion := int64(fee) - int64(resourceFee)
	return []LintIssue{{
		Rule:     "resource-fee-exceeds-fee",
		Severity: LintError,
		Path:     feePath(env),
		Line:     1,
		Message: fmt.Sprintf(
			"fee %d = resource %d + inclusion %d; the Soroban resource fee exceeds the fee bid",
			fee, resourceFee, inclusion,
		),
		Hint: "raise the fee to at least the resource fee plus the base fee for every operation",
	}}
}

// lintFeeBumpMinimum applies the CAP-15 fee-bump minimum: the outer fee source
// pays for the inner operations plus one fee-bump operation, at no lower
// inclusion rate than the inner transaction. Soroban resource fee is carried
// over separately and excluded from the inclusion-rate comparison.
func lintFeeBumpMinimum(env *xdr.TransactionEnvelope) []LintIssue {
	if envelopeArm(env) != variantFeeBump {
		return nil
	}
	outer := int64(env.FeeBump.Tx.Fee)
	innerTx := env.FeeBump.Tx.InnerTx.V1.Tx
	innerFee := uint64(innerTx.Fee)
	innerOps := len(innerTx.Operations)
	resourceFee := uint64(0)
	if data := sorobanDataFromEnvelope(env); data != nil && data.ResourceFee > 0 {
		resourceFee = uint64(data.ResourceFee)
	}

	inclusionFee := uint64(0)
	if innerFee >= resourceFee {
		inclusionFee = innerFee - resourceFee
	}
	innerRate := uint64(0)
	if innerOps > 0 {
		innerRate = ceilDiv(inclusionFee, uint64(innerOps))
	}
	bumpOps := uint64(innerOps + 1)
	rateMinimum := innerRate * bumpOps
	baseMinimum := bumpOps * DefaultBaseFee
	requiredInclusion := rateMinimum
	if baseMinimum > requiredInclusion {
		requiredInclusion = baseMinimum
	}
	required := requiredInclusion + resourceFee

	if outer >= 0 && uint64(outer) >= required {
		return nil
	}
	return []LintIssue{{
		Rule:     "fee-bump-fee-too-low",
		Severity: LintError,
		Path:     "FeeBump.Tx.Fee",
		Line:     1,
		Message: fmt.Sprintf(
			"fee-bump fee bid of %d stroops is below the computed minimum of %d stroops (inner inclusion rate %d stroops/op across %d charged operations, inner resource fee %d stroops)",
			outer, required, innerRate, bumpOps, resourceFee,
		),
		Hint: "raise the outer fee to cover max(CAP-15 inclusion minimum, inner inclusion rate) plus the inner Soroban resource fee",
	}}
}

func ceilDiv(n, d uint64) uint64 {
	if d == 0 {
		return 0
	}
	return (n + d - 1) / d
}

func canonicalLedgerKey(key xdr.LedgerKey) (string, error) {
	bytes, err := key.MarshalBinary()
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

func lintFootprintKeyConflict(env *xdr.TransactionEnvelope) []LintIssue {
	footprint, ok := FootprintFromEnvelope(env)
	if !ok {
		return nil
	}
	readOnly := make(map[string]struct{}, len(footprint.ReadOnly))
	for _, key := range footprint.ReadOnly {
		id, err := canonicalLedgerKey(key)
		if err == nil {
			readOnly[id] = struct{}{}
		}
	}
	var issues []LintIssue
	for _, key := range footprint.ReadWrite {
		id, err := canonicalLedgerKey(key)
		if err != nil {
			continue
		}
		if _, conflict := readOnly[id]; conflict {
			label, _ := ledgerKeySummary(key)
			if label == "" {
				label = "LedgerKey " + id
			}
			issues = append(issues, LintIssue{
				Rule:     "footprint-key-conflict",
				Severity: LintError,
				Path:     "SorobanTransactionData.Resources.Footprint",
				Line:     1,
				Message:  "ledger key appears in both read-only and read-write sets: " + label,
				Hint:     "remove the key from one of the two footprint sets",
			})
		}
	}
	return issues
}

func lintFootprintDuplicateKey(env *xdr.TransactionEnvelope) []LintIssue {
	footprint, ok := FootprintFromEnvelope(env)
	if !ok {
		return nil
	}
	var issues []LintIssue
	check := func(setName string, keys []xdr.LedgerKey) {
		seen := make(map[string]struct{}, len(keys))
		for _, key := range keys {
			id, err := canonicalLedgerKey(key)
			if err != nil {
				continue
			}
			if _, duplicate := seen[id]; duplicate {
				label, _ := ledgerKeySummary(key)
				if label == "" {
					label = "LedgerKey " + id
				}
				issues = append(issues, LintIssue{
					Rule:     "footprint-duplicate-key",
					Severity: LintWarning,
					Path:     "SorobanTransactionData.Resources.Footprint." + setName,
					Line:     1,
					Message:  "ledger key appears more than once in " + setName + ": " + label,
					Hint:     "remove duplicate ledger keys from the footprint",
				})
				continue
			}
			seen[id] = struct{}{}
		}
	}
	check("ReadOnly", footprint.ReadOnly)
	check("ReadWrite", footprint.ReadWrite)
	return issues
}

func lintFootprintContractInstanceMissing(env *xdr.TransactionEnvelope) []LintIssue {
	footprint, ok := FootprintFromEnvelope(env)
	if !ok {
		return nil
	}
	present := make(map[string]struct{}, len(footprint.ReadOnly)+len(footprint.ReadWrite))
	for _, key := range append(append([]xdr.LedgerKey{}, footprint.ReadOnly...), footprint.ReadWrite...) {
		id, err := canonicalLedgerKey(key)
		if err == nil {
			present[id] = struct{}{}
		}
	}

	var issues []LintIssue
	for i, op := range envelopeOperations(env) {
		invoke := op.Body.InvokeHostFunctionOp
		if invoke == nil || invoke.HostFunction.InvokeContract == nil {
			continue
		}
		address := invoke.HostFunction.InvokeContract.ContractAddress
		instanceKey := xdr.LedgerKey{
			Type: xdr.LedgerEntryTypeContractData,
			ContractData: &xdr.LedgerKeyContractData{
				Contract:   address,
				Key:        xdr.ScVal{Type: xdr.ScValTypeScvLedgerKeyContractInstance},
				Durability: xdr.ContractDataDurabilityPersistent,
			},
		}
		id, err := canonicalLedgerKey(instanceKey)
		if err != nil {
			continue
		}
		if _, ok := present[id]; ok {
			continue
		}
		issues = append(issues, LintIssue{
			Rule:     "footprint-contract-instance-missing",
			Severity: LintWarning,
			Path:     fmt.Sprintf("V1.Tx.Operations[%d].Body.InvokeHostFunctionOp", i),
			Line:     i + 1,
			Message:  "invoke_contract targets a contract whose instance key is absent from the Soroban footprint",
			Hint:     "include the contract instance ledger key in ReadOnly or ReadWrite",
		})
	}
	return issues
}

// lintMissingSignatures checks both the outer and inner signature sets of a
// fee-bump envelope, since Core requires the inner transaction to be signed
// even though the outer fee source sponsors it.
func lintMissingSignatures(env *xdr.TransactionEnvelope) []LintIssue {
	var issues []LintIssue
	add := func(path, what string) {
		issues = append(issues, LintIssue{
			Rule:     "missing-signatures",
			Severity: LintError,
			Path:     path,
			Line:     1,
			Message:  "the envelope has no " + what + " signatures",
			Hint:     "sign the transaction hash with every required key before submitting it",
		})
	}
	switch envelopeArm(env) {
	case variantV1:
		if len(env.V1.Signatures) == 0 {
			add("V1.Signatures", "transaction")
		}
	case variantV0:
		if len(env.V0.Signatures) == 0 {
			add("V0.Signatures", "transaction")
		}
	case variantFeeBump:
		if len(env.FeeBump.Signatures) == 0 {
			add("FeeBump.Signatures", "fee-bump")
		}
		if len(env.FeeBump.Tx.InnerTx.V1.Signatures) == 0 {
			add("FeeBump.Tx.InnerTx.V1.Signatures", "inner transaction")
		}
	}
	return issues
}

// lintInvertedBounds flags preconditions whose maximum precedes their minimum.
// A zero MaxTime or MaxLedger means "no upper bound", so it is not compared.
func lintInvertedBounds(env *xdr.TransactionEnvelope) []LintIssue {
	if envelopeArm(env) == variantInvalid {
		return nil
	}
	var issues []LintIssue

	if tb := env.TimeBounds(); tb != nil {
		if uint64(tb.MaxTime) != 0 && tb.MinTime > tb.MaxTime {
			issues = append(issues, LintIssue{
				Rule:     "inverted-timebounds",
				Severity: LintError,
				Path:     "TimeBounds",
				Line:     1,
				Message: fmt.Sprintf(
					"time bounds are inverted: minTime %d is after maxTime %d",
					tb.MinTime, tb.MaxTime,
				),
				Hint: "set minTime <= maxTime, or set maxTime to 0 to remove the upper bound",
			})
		}
	}

	if lb := env.LedgerBounds(); lb != nil {
		if uint32(lb.MaxLedger) != 0 && lb.MinLedger > lb.MaxLedger {
			issues = append(issues, LintIssue{
				Rule:     "inverted-timebounds",
				Severity: LintError,
				Path:     "LedgerBounds",
				Line:     1,
				Message: fmt.Sprintf(
					"ledger bounds are inverted: minLedger %d is after maxLedger %d",
					lb.MinLedger, lb.MaxLedger,
				),
				Hint: "set minLedger <= maxLedger, or set maxLedger to 0 to remove the upper bound",
			})
		}
	}

	return issues
}

// lintUnreachableOperations reports operations that follow an account merge.
// A merged source account no longer exists, so later operations that debit it
// cannot execute; Core treats the transaction as malformed. The finding is a
// warning because the merge may target a different account than the source,
// in which case only the author can say whether the ordering was intended.
func lintUnreachableOperations(env *xdr.TransactionEnvelope) []LintIssue {
	ops := envelopeOperations(env)
	var issues []LintIssue
	mergedAt := -1
	for i, op := range ops {
		if mergedAt >= 0 {
			issues = append(issues, LintIssue{
				Rule:     "unreachable-operation",
				Severity: LintWarning,
				Path:     fmt.Sprintf("Operations[%d]", i),
				Line:     i + 1,
				Message: fmt.Sprintf(
					"operation %d follows the account merge at operation %d and may never execute",
					i, mergedAt,
				),
				Hint: "place ACCOUNT_MERGE last, or remove the operations after it",
			})
			continue
		}
		if op.Body.Type == xdr.OperationTypeAccountMerge {
			mergedAt = i
		}
	}
	return issues
}

// envelopeLedgerHint returns the transaction's current-ledger hint from its
// ledger bounds: MinLedger when set, otherwise MaxLedger. It returns 0 when
// the envelope carries no ledger bounds, so the caller can skip the gap check.
func envelopeLedgerHint(env *xdr.TransactionEnvelope) uint32 {
	var lb *xdr.LedgerBounds
	switch envelopeArm(env) {
	case variantV1:
		lb = env.V1.Tx.LedgerBounds()
	case variantFeeBump:
		lb = env.FeeBump.Tx.InnerTx.V1.Tx.LedgerBounds()
	default:
		return 0
	}
	if lb == nil {
		return 0
	}
	if lb.MinLedger != 0 {
		return uint32(lb.MinLedger)
	}
	return uint32(lb.MaxLedger)
}

// authEntryAddressCredentials extracts the address credentials from any of
// the address-bearing Soroban credentials arms.
func authEntryAddressCredentials(c xdr.SorobanCredentials) (xdr.SorobanAddressCredentials, bool) {
	switch c.Type {
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddress:
		if c.Address != nil {
			return *c.Address, true
		}
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddressV2:
		if c.AddressV2 != nil {
			return *c.AddressV2, true
		}
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddressWithDelegates:
		if c.AddressWithDelegates != nil {
			return c.AddressWithDelegates.AddressCredentials, true
		}
	}
	return xdr.SorobanAddressCredentials{}, false
}

// lintAuthEntryTTL applies the default threshold. It is the Check entry point
// so direct callers and rule introspection see the same behaviour.
func lintAuthEntryTTL(env *xdr.TransactionEnvelope) []LintIssue {
	return lintAuthEntryTTLWithOptions(env, lintOptions{AuthEntryTTLThreshold: DefaultAuthEntryTTLThreshold})
}

// lintAuthEntryTTLWithOptions flags Soroban authorization entries whose
// signatureExpirationLedger is already past or too close to the current-ledger
// hint. A tight TTL fails as soon as inclusion is delayed by a few ledgers.
func lintAuthEntryTTLWithOptions(env *xdr.TransactionEnvelope, opts lintOptions) []LintIssue {
	if envelopeArm(env) == variantInvalid {
		return nil
	}
	threshold := opts.AuthEntryTTLThreshold
	if threshold == 0 {
		threshold = DefaultAuthEntryTTLThreshold
	}
	hint := envelopeLedgerHint(env)
	ops := envelopeOperations(env)
	var issues []LintIssue
	for i, op := range ops {
		if op.Body.Type != xdr.OperationTypeInvokeHostFunction {
			continue
		}
		hostOp, ok := op.Body.GetInvokeHostFunctionOp()
		if !ok {
			continue
		}
		for j, entry := range hostOp.Auth {
			creds, ok := authEntryAddressCredentials(entry.Credentials)
			if !ok {
				continue
			}
			expiration := uint32(creds.SignatureExpirationLedger)
			var problem string
			switch {
			case hint == 0 && expiration == 0:
				problem = "SignatureExpirationLedger is 0, so the authorization is already expired"
			case hint == 0:
				continue
			case expiration <= hint:
				problem = fmt.Sprintf(
					"SignatureExpirationLedger %d is already at or behind the transaction's ledger hint %d",
					expiration, hint)
			case expiration-hint < threshold:
				problem = fmt.Sprintf(
					"SignatureExpirationLedger %d is only %d ledger(s) after the transaction's ledger hint %d, below the %d-ledger safety margin",
					expiration, expiration-hint, hint, threshold)
			default:
				continue
			}
			issues = append(issues, LintIssue{
				Rule:     "auth-entry-ttl-too-tight",
				Severity: LintWarning,
				Path:     fmt.Sprintf("Operations[%d].Body.InvokeHostFunctionOp.Auth[%d]", i, j),
				Line:     i + 1,
				Message:  problem + "; inclusion delayed by a few ledgers will expire the authorization",
				Hint:     "raise SignatureExpirationLedger (or re-simulate the authorization) so it stays valid for enough ledgers beyond the transaction's ledger bounds",
			})
		}
	}
	return issues
}

// lintSetOptionsLockout flags SetOptions operations that would plausibly
// remove every usable signer for the account: setting all signing thresholds
// to zero, or zeroing the master weight while also removing a signer.
func lintSetOptionsLockout(env *xdr.TransactionEnvelope) []LintIssue {
	ops := envelopeOperations(env)
	var issues []LintIssue
	for i, op := range ops {
		if op.Body.Type != xdr.OperationTypeSetOptions {
			continue
		}
		body, ok := op.Body.GetSetOptionsOp()
		if !ok {
			continue
		}
		thresholdsZero := body.LowThreshold != nil && *body.LowThreshold == 0 &&
			body.MedThreshold != nil && *body.MedThreshold == 0 &&
			body.HighThreshold != nil && *body.HighThreshold == 0
		masterZero := body.MasterWeight != nil && *body.MasterWeight == 0
		masterKept := body.MasterWeight != nil && *body.MasterWeight > 0
		removesSigner := body.Signer != nil && body.Signer.Weight == 0
		signerKept := body.Signer != nil && body.Signer.Weight > 0

		var problems []string
		if thresholdsZero && !signerKept {
			problems = append(problems, "sets low, medium and high signing thresholds to 0")
		}
		if removesSigner && !masterKept && !signerKept && (masterZero || body.MasterWeight == nil) {
			problems = append(problems, "removes a signer (weight 0) with no positive signer weight or master weight left in the operation")
		}
		if len(problems) == 0 {
			continue
		}
		issues = append(issues, LintIssue{
			Rule:     "setopt-lockout-risk",
			Severity: LintWarning,
			Path:     fmt.Sprintf("Operations[%d].Body.SetOptionsOp", i),
			Line:     i + 1,
			Message:  "this SetOptions operation " + strings.Join(problems, " and ") + ", which can leave the account unable to sign for itself",
			Hint:     "keep at least one signer with sufficient weight (or the master weight above 0) and leave signing thresholds usable before submitting",
		})
	}
	return issues
}

// lintRedundantOperations reports operations that do no useful work:
//
//   - a path payment whose send and destination assets are the same and whose
//     path is empty, so nothing is converted. A plain Payment says the same
//     thing without involving the order books;
//   - an operation that is byte-for-byte identical (including its source
//     account) to the operation immediately before it. Repeating a
//     ChangeTrust or SetOptions has no further effect, and repeating a
//     Payment is usually a copy-and-paste slip.
//
// Both findings are warnings: a repeated payment can be deliberate, and lint
// has no ledger state, so it cannot tell whether a ChangeTrust limit already
// matches the account's current trustline. Only the repeated-in-this-envelope
// case is detectable offline.
func lintRedundantOperations(env *xdr.TransactionEnvelope) []LintIssue {
	ops := envelopeOperations(env)
	var issues []LintIssue
	var prev []byte
	for i, op := range ops {
		if asset, ok := selfConvertingPathPayment(op); ok {
			issues = append(issues, LintIssue{
				Rule:     "redundant-operation",
				Severity: LintWarning,
				Path:     fmt.Sprintf("Operations[%d]", i),
				Line:     i + 1,
				Message: fmt.Sprintf(
					"operation %d is a path payment that sends and receives %s with no intermediate path, so nothing is converted",
					i, asset,
				),
				Hint: "use a Payment operation, or add the conversion path you intended",
			})
		}

		// Operations that cannot be marshalled are not comparable; skip them
		// rather than guess.
		cur, err := op.MarshalBinary()
		if err != nil {
			prev = nil
			continue
		}
		if prev != nil && bytes.Equal(prev, cur) {
			issues = append(issues, LintIssue{
				Rule:     "redundant-operation",
				Severity: LintWarning,
				Path:     fmt.Sprintf("Operations[%d]", i),
				Line:     i + 1,
				Message: fmt.Sprintf(
					"operation %d is identical to operation %d (same type, source and arguments)",
					i, i-1,
				),
				Hint: "remove the duplicate unless the repeat is intentional",
			})
		}
		prev = cur
	}
	return issues
}

// selfConvertingPathPayment reports whether op is a path payment (strict send
// or strict receive) whose send and destination assets are equal and whose
// path is empty. It returns the asset's display string.
func selfConvertingPathPayment(op xdr.Operation) (string, bool) {
	switch op.Body.Type {
	case xdr.OperationTypePathPaymentStrictReceive:
		pp := op.Body.PathPaymentStrictReceiveOp
		if pp != nil && len(pp.Path) == 0 && pp.SendAsset.Equals(pp.DestAsset) {
			return pp.SendAsset.StringCanonical(), true
		}
	case xdr.OperationTypePathPaymentStrictSend:
		pp := op.Body.PathPaymentStrictSendOp
		if pp != nil && len(pp.Path) == 0 && pp.SendAsset.Equals(pp.DestAsset) {
			return pp.SendAsset.StringCanonical(), true
		}
	}
	return "", false
}

func lintDuplicateTrustlineLimit(env *xdr.TransactionEnvelope) []LintIssue {
	ops := envelopeOperations(env)
	type tlKey struct {
		source string
		line   string
	}
	seen := make(map[tlKey]xdr.Int64)
	var issues []LintIssue
	for i, op := range ops {
		if op.Body.Type != xdr.OperationTypeChangeTrust {
			continue
		}
		ct := op.Body.ChangeTrustOp
		if ct == nil {
			continue
		}
		lineBytes, err := ct.Line.MarshalBinary()
		if err != nil {
			continue
		}
		src := ""
		if op.SourceAccount != nil {
			src = op.SourceAccount.Address()
		}
		key := tlKey{source: src, line: hex.EncodeToString(lineBytes)}
		if prevLimit, ok := seen[key]; ok && prevLimit == ct.Limit {
			issues = append(issues, LintIssue{
				Rule:     "duplicate-trustline-limit",
				Severity: LintWarning,
				Path:     fmt.Sprintf("Operations[%d]", i),
				Line:     i + 1,
				Message: fmt.Sprintf(
					"operation %d sets the same ChangeTrust limit (%d) for the same trustline as an earlier operation",
					i, ct.Limit,
				),
				Hint: "remove the redundant ChangeTrust operation",
			})
		}
		seen[key] = ct.Limit
	}
	return issues
}

func lintEmptyPathCrossAsset(env *xdr.TransactionEnvelope) []LintIssue {
	var issues []LintIssue
	for i, op := range envelopeOperations(env) {
		var sendAsset, destAsset xdr.Asset
		var path []xdr.Asset
		switch op.Body.Type {
		case xdr.OperationTypePathPaymentStrictReceive:
			if op.Body.PathPaymentStrictReceiveOp == nil {
				continue
			}
			sendAsset = op.Body.PathPaymentStrictReceiveOp.SendAsset
			destAsset = op.Body.PathPaymentStrictReceiveOp.DestAsset
			path = op.Body.PathPaymentStrictReceiveOp.Path
		case xdr.OperationTypePathPaymentStrictSend:
			if op.Body.PathPaymentStrictSendOp == nil {
				continue
			}
			sendAsset = op.Body.PathPaymentStrictSendOp.SendAsset
			destAsset = op.Body.PathPaymentStrictSendOp.DestAsset
			path = op.Body.PathPaymentStrictSendOp.Path
		default:
			continue
		}
		if len(path) != 0 || sendAsset.Equals(destAsset) {
			continue
		}
		issues = append(issues, LintIssue{
			Rule:     "empty-path-cross-asset",
			Severity: LintWarning,
			Path:     fmt.Sprintf("Operations[%d]", i),
			Line:     i + 1,
			Message:  fmt.Sprintf("path payment from %s to %s has an empty intermediary path; this requires a direct orderbook pair", sendAsset.StringCanonical(), destAsset.StringCanonical()),
			Hint:     "Add intermediary assets to the path, or use the pathfinder API to discover routes",
		})
	}
	return issues
}

func lintDuplicateSourceHint(env *xdr.TransactionEnvelope) []LintIssue {
	ops := envelopeOperations(env)
	first := make(map[string]int)
	var issues []LintIssue
	for i, op := range ops {
		if op.SourceAccount == nil {
			continue
		}
		source := op.SourceAccount.Address()
		if previous, ok := first[source]; ok {
			issues = append(issues, LintIssue{
				Rule:     "duplicate-source-hint",
				Severity: LintWarning,
				Path:     fmt.Sprintf("Operations[%d]", i),
				Line:     i + 1,
				Message:  fmt.Sprintf("operations %d and %d both override source to %s; verify this is intentional", previous+1, i+1, source),
				Hint:     "confirm these operations are intentionally assigned to the same explicit source account",
			})
			continue
		}
		first[source] = i
	}
	return issues
}

func lintTimeBoundsUnbounded(env *xdr.TransactionEnvelope) []LintIssue {
	if envelopeArm(env) == variantInvalid {
		return nil
	}
	tb := env.TimeBounds()
	if tb == nil {
		return nil
	}
	if uint64(tb.MaxTime) != 0 {
		return nil
	}
	return []LintIssue{{
		Rule:     "timebounds-unbounded",
		Severity: LintWarning,
		Path:     "TimeBounds.MaxTime",
		Line:     1,
		Message:  "the time bounds have no upper limit (maxTime is 0), so the transaction never expires",
		Hint:     "set maxTime to a near-future Unix timestamp so an unsubmitted transaction cannot be replayed later",
	}}
}

func lintTimeBoundsExpired(env *xdr.TransactionEnvelope) []LintIssue {
	if envelopeArm(env) == variantInvalid {
		return nil
	}
	tb := env.TimeBounds()
	if tb == nil {
		return nil
	}
	maxTime := uint64(tb.MaxTime)
	if maxTime == 0 {
		return nil
	}
	now := time.Now().Unix()
	if now < 0 || maxTime >= uint64(now) {
		return nil
	}
	return []LintIssue{{
		Rule:     "timebounds-expired",
		Severity: LintError,
		Path:     "TimeBounds.MaxTime",
		Line:     1,
		Message: fmt.Sprintf(
			"the transaction expired at %s (maxTime %d) and can no longer be included in a ledger",
			time.Unix(int64(maxTime), 0).UTC().Format(time.RFC3339), maxTime,
		),
		Hint: "rebuild the transaction with a maxTime in the future and sign it again",
	}}
}
