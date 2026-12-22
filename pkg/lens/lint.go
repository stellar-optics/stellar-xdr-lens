package lens

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"sync"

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
	// Rules limits the run to the named rules. An empty list runs every
	// registered rule.
	Rules []string
	// DisableRules skips the named rules after Rules selection.
	DisableRules []string
	// SeverityOverrides replaces the severity of findings for a rule. Keys
	// are rule names and values are LintError or LintWarning.
	SeverityOverrides map[string]LintSeverity
}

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
	return cfg
}

// HasErrors reports whether any finding is an error.
func HasLintErrors(issues []LintIssue) bool {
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
		Description:     "the fee bid is below base fee times operation count",
		Check:           lintFeeSufficiency,
		CheckWithConfig: lintFeeSufficiencyWithConfig,
	},
	{
		Name:        "fee-bump-fee-too-low",
		Description: "the fee-bump fee is below the inner transaction fee",
		Check:       lintFeeBumpMinimum,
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
		Name:        "redundant-operation",
		Description: "a path payment converts an asset to itself, or an operation repeats the one before it",
		Check:       lintRedundantOperations,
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
func RegisterLintRule(rule LintRule) {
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
func LintEnvelope(env *xdr.TransactionEnvelope, configs ...LintConfig) []LintIssue {
	cfg := LintConfig{}
	if len(configs) > 0 {
		cfg = configs[0]
	}
	return LintEnvelopeWithConfig(env, cfg)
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

func lintZeroFeeBid(env *xdr.TransactionEnvelope) []LintIssue {
	if envelopeArm(env) == variantInvalid {
		return nil
	}
	if envelopeFee(env) != 0 {
		return nil
	}
	return []LintIssue{{
		Rule:     "zero-fee-bid",
		Severity: LintError,
		Path:     feePath(env),
		Line:     1,
		Message:  "the transaction bids a zero fee",
		Hint:     "Stellar Core rejects zero-fee transactions; set the fee to at least the number of operations times the base fee (100 stroops)",
	}}
}

// lintFeeSufficiency implements issue #325: fee >= op_count * base fee.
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
	if fee == 0 {
		// The zero-fee rule already reports the strongest form of this
		// finding, so do not duplicate it here.
		return nil
	}
	minFee := uint64(len(ops)) * baseFee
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

// lintFeeBumpMinimum verifies that the outer fee bid covers the inner fee.
// Stellar Core requires the fee-bump fee to be at least the inner fee so the
// fee source funds the whole transaction.
func lintFeeBumpMinimum(env *xdr.TransactionEnvelope) []LintIssue {
	if envelopeArm(env) != variantFeeBump {
		return nil
	}
	outer := int64(env.FeeBump.Tx.Fee)
	inner := uint64(env.FeeBump.Tx.InnerTx.V1.Tx.Fee)
	if outer >= 0 && uint64(outer) >= inner {
		return nil
	}
	return []LintIssue{{
		Rule:     "fee-bump-fee-too-low",
		Severity: LintError,
		Path:     "FeeBump.Tx.Fee",
		Line:     1,
		Message: fmt.Sprintf(
			"fee-bump fee bid of %d stroops is below the inner transaction fee of %d stroops",
			outer, inner,
		),
		Hint: "raise the fee-bump fee to at least the inner transaction fee so the fee source covers it",
	}}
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
