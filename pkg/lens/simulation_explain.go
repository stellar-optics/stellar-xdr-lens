package lens

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// SimulationKind names the root-cause category of a simulateTransaction
// failure. It is a stable, machine-readable value for scripts and CI gates.
type simulationKind string

const (
	// SimulationKindSuccess indicates simulation reported no error.
	simulationKindSuccess simulationKind = "success"
	// SimulationKindMissingFootprint indicates the footprint omits keys the
	// contract reads or writes.
	simulationKindMissingFootprint simulationKind = "missing_footprint"
	// SimulationKindCPUExceeded indicates the declared CPU budget was too small.
	simulationKindCPUExceeded simulationKind = "cpu_exceeded"
	// SimulationKindMemoryExceeded indicates the declared memory budget was too small.
	simulationKindMemoryExceeded simulationKind = "memory_exceeded"
	// SimulationKindInsufficientFee indicates the refundable fee cannot cover
	// rent and events.
	simulationKindInsufficientFee simulationKind = "insufficient_fee"
	// SimulationKindArchivedEntry indicates the footprint touches an archived entry.
	simulationKindArchivedEntry simulationKind = "archived_entry"
	// SimulationKindAuthMissing indicates required Soroban auth entries are absent.
	simulationKindAuthMissing simulationKind = "auth_missing"
	// SimulationKindContractTrapped indicates the contract panicked or returned an error.
	simulationKindContractTrapped simulationKind = "contract_trapped"
	// SimulationKindInvalidInput indicates the request itself was malformed.
	simulationKindInvalidInput simulationKind = "invalid_input"
	// SimulationKindUnknown covers errors that match no known pattern.
	simulationKindUnknown simulationKind = "unknown"
)

// SimulationResponse is the offline subset of a Soroban RPC
// simulateTransaction response that lens diagnoses. It mirrors the JSON field
// names so callers can unmarshal an RPC payload directly, but lens never
// fetches it: callers supply the response they already hold.
type SimulationResponse struct {
	// Error is the RPC error string. Empty means simulation succeeded.
	Error string `json:"error,omitempty"`
	// MissingKeys lists footprint keys the error names, when known.
	MissingKeys []string `json:"missingKeys,omitempty"`
	// CPUInstructionsUsed and CPUInstructionsLimit describe the CPU budget.
	CPUInstructionsUsed uint64 `json:"cpuInstructionsUsed,omitempty"`
	// CPUInstructionsLimit is the declared CPU budget, when known.
	CPUInstructionsLimit uint64 `json:"cpuInstructionsLimit,omitempty"`
	// MemoryBytesUsed and MemoryBytesLimit describe the memory budget.
	MemoryBytesUsed uint64 `json:"memoryBytesUsed,omitempty"`
	// MemoryBytesLimit is the declared memory budget, when known.
	MemoryBytesLimit uint64 `json:"memoryBytesLimit,omitempty"`
	// MinResourceFee is the minimum refundable fee simulation recommends, in
	// stroops. The RPC sends it as a JSON string; UnmarshalJSON accepts both
	// string and numeric forms.
	MinResourceFee int64 `json:"minResourceFee,omitempty"`
	// TransactionData is the base64 SorobanTransactionData the RPC recommends
	// for the transaction (the real simulateTransaction field name).
	TransactionData string `json:"transactionData,omitempty"`
	// RestorePreamble is set when a restore-footprint operation must run first.
	RestorePreamble *simulationRestorePreamble `json:"restorePreamble,omitempty"`
	// LatestLedger is the ledger the RPC simulated against.
	LatestLedger uint32 `json:"latestLedger,omitempty"`
}

// SimulationRestorePreamble is the restore-footprint preamble returned by
// simulateTransaction when archived entries must be restored before execution.
type simulationRestorePreamble struct {
	TransactionData string `json:"transactionData,omitempty"`
	MinResourceFee  int64  `json:"minResourceFee,omitempty"`
}

// UnmarshalJSON accepts minResourceFee as either a JSON string or a number.
func (r *simulationRestorePreamble) UnmarshalJSON(data []byte) error {
	var aux struct {
		TransactionData string          `json:"transactionData"`
		MinResourceFee  json.RawMessage `json:"minResourceFee"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	r.TransactionData = aux.TransactionData
	r.MinResourceFee = parseFlexibleInt64(aux.MinResourceFee)
	return nil
}

// UnmarshalJSON accepts the real simulateTransaction response schema,
// including string-encoded minResourceFee and legacy cost counters, while
// keeping the lens-specific structured fields usable.
func (r *SimulationResponse) UnmarshalJSON(data []byte) error {
	var aux struct {
		Error                string                     `json:"error"`
		MissingKeys          []string                   `json:"missingKeys"`
		CPUInstructionsUsed  uint64                     `json:"cpuInstructionsUsed"`
		CPUInstructionsLimit uint64                     `json:"cpuInstructionsLimit"`
		MemoryBytesUsed      uint64                     `json:"memoryBytesUsed"`
		MemoryBytesLimit     uint64                     `json:"memoryBytesLimit"`
		MinResourceFee       json.RawMessage            `json:"minResourceFee"`
		TransactionData      string                     `json:"transactionData"`
		RestorePreamble      *simulationRestorePreamble `json:"restorePreamble"`
		LatestLedger         uint32                     `json:"latestLedger"`
		Cost                 *struct {
			CPUInsns json.RawMessage `json:"cpuInsns"`
			MemBytes json.RawMessage `json:"memBytes"`
		} `json:"cost"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	r.Error = aux.Error
	r.MissingKeys = aux.MissingKeys
	r.CPUInstructionsUsed = aux.CPUInstructionsUsed
	r.CPUInstructionsLimit = aux.CPUInstructionsLimit
	r.MemoryBytesUsed = aux.MemoryBytesUsed
	r.MemoryBytesLimit = aux.MemoryBytesLimit
	r.MinResourceFee = parseFlexibleInt64(aux.MinResourceFee)
	r.TransactionData = aux.TransactionData
	r.RestorePreamble = aux.RestorePreamble
	r.LatestLedger = aux.LatestLedger
	if aux.Cost != nil {
		if r.CPUInstructionsUsed == 0 {
			r.CPUInstructionsUsed = parseFlexibleUint64(aux.Cost.CPUInsns)
		}
		if r.MemoryBytesUsed == 0 {
			r.MemoryBytesUsed = parseFlexibleUint64(aux.Cost.MemBytes)
		}
	}
	return nil
}

func parseFlexibleInt64(raw json.RawMessage) int64 {
	if len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil {
			return 0
		}
		return v
	}
	var v int64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0
	}
	return v
}

func parseFlexibleUint64(raw json.RawMessage) uint64 {
	if len(raw) == 0 || string(raw) == "null" {
		return 0
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		v, err := strconv.ParseUint(strings.TrimSpace(s), 10, 64)
		if err != nil {
			return 0
		}
		return v
	}
	var v uint64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0
	}
	return v
}

// SimulationDiagnosis explains a simulateTransaction failure in plain English.
type simulationDiagnosis struct {
	// Success reports whether simulation succeeded.
	Success bool `json:"success"`
	// Kind is the machine-readable root-cause category.
	Kind simulationKind `json:"kind"`
	// Summary explains the failure in one or two sentences.
	Summary string `json:"summary"`
	// Hint suggests what to do about it. Empty on success.
	Hint string `json:"hint,omitempty"`
	// MissingKeys lists footprint keys to add, when the failure names them.
	MissingKeys []string `json:"missingKeys,omitempty"`
	// Detail carries the raw error text for log correlation.
	Detail string `json:"detail,omitempty"`
}

// SimulationResourceUsage summarises the resource costs reported by a
// simulation response. Counters come from transactionData when it decodes.
type simulationResourceUsage struct {
	CPUInstructions int64 `json:"cpuInstructions"`
	MemoryBytes     int64 `json:"memoryBytes"`
	DiskReadBytes   int64 `json:"diskReadBytes"`
	WriteBytes      int64 `json:"writeBytes"`
}

// SimulationRestoreSummary describes the restore preamble when present.
type simulationRestoreSummary struct {
	Required        bool   `json:"required"`
	MinResourceFee  int64  `json:"minResourceFee,omitempty"`
	TransactionData string `json:"transactionData,omitempty"`
}

// SimulationExplanation is the offline explanation of a simulateTransaction
// JSON response: outcome, refundable fee, resource usage and restore preamble.
type simulationExplanation struct {
	SchemaVersion   int                       `json:"schemaVersion"`
	Success         bool                      `json:"success"`
	Kind            simulationKind            `json:"kind"`
	Summary         string                    `json:"summary"`
	Hint            string                    `json:"hint,omitempty"`
	Detail          string                    `json:"detail,omitempty"`
	RefundableFee   int64                     `json:"refundableFee,omitempty"`
	Resources       simulationResourceUsage   `json:"resources"`
	RestorePreamble *simulationRestoreSummary `json:"restorePreamble,omitempty"`
}

// SummarizeSimulationResponse explains a parsed simulateTransaction response.
func SummarizeSimulationResponse(resp *SimulationResponse) (*simulationExplanation, error) {
	diag, err := DiagnoseSimulationResponse(resp)
	if err != nil {
		return nil, err
	}
	exp := &simulationExplanation{
		SchemaVersion: 1,
		Success:       diag.Success,
		Kind:          diag.Kind,
		Summary:       diag.Summary,
		Hint:          diag.Hint,
		Detail:        diag.Detail,
		RefundableFee: resp.MinResourceFee,
		Resources: simulationResourceUsage{
			CPUInstructions: int64(resp.CPUInstructionsUsed),
			MemoryBytes:     int64(resp.MemoryBytesUsed),
		},
	}
	if data, ok := decodeSimulationTransactionData(resp.TransactionData); ok {
		if exp.RefundableFee == 0 {
			exp.RefundableFee = int64(data.ResourceFee)
		}
		exp.Resources.CPUInstructions = int64(data.Resources.Instructions)
		exp.Resources.DiskReadBytes = int64(data.Resources.DiskReadBytes)
		exp.Resources.WriteBytes = int64(data.Resources.WriteBytes)
	}
	if resp.RestorePreamble != nil {
		restore := &simulationRestoreSummary{
			Required:        true,
			MinResourceFee:  resp.RestorePreamble.MinResourceFee,
			TransactionData: resp.RestorePreamble.TransactionData,
		}
		if data, ok := decodeSimulationTransactionData(resp.RestorePreamble.TransactionData); ok && restore.MinResourceFee == 0 {
			restore.MinResourceFee = int64(data.ResourceFee)
		}
		exp.RestorePreamble = restore
	}
	return exp, nil
}

// ExplainSimulationResponse is an alias for SummarizeSimulationResponse.
func explainSimulationResponse(resp *SimulationResponse) (*simulationExplanation, error) {
	return SummarizeSimulationResponse(resp)
}

func decodeSimulationTransactionData(payload string) (xdr.SorobanTransactionData, bool) {
	var data xdr.SorobanTransactionData
	if strings.TrimSpace(payload) == "" {
		return data, false
	}
	if err := xdr.SafeUnmarshalBase64(strings.TrimSpace(payload), &data); err != nil {
		return xdr.SorobanTransactionData{}, false
	}
	return data, true
}

// String renders the explanation as a stable human-readable block.
func (e *simulationExplanation) String() string {
	if e == nil {
		return ""
	}
	var b strings.Builder
	status := "succeeded"
	if !e.Success {
		status = "failed"
	}
	fmt.Fprintf(&b, "Simulation: %s (%s)\n", status, e.Kind)
	fmt.Fprintf(&b, "Summary: %s\n", e.Summary)
	if e.Hint != "" {
		fmt.Fprintf(&b, "Hint: %s\n", e.Hint)
	}
	if e.Detail != "" {
		fmt.Fprintf(&b, "Detail: %s\n", e.Detail)
	}
	fmt.Fprintf(&b, "Refundable fee: %d stroops\n", e.RefundableFee)
	fmt.Fprintf(&b, "Resource usage:\n")
	fmt.Fprintf(&b, "  CPU instructions: %d\n", e.Resources.CPUInstructions)
	fmt.Fprintf(&b, "  Memory bytes: %d\n", e.Resources.MemoryBytes)
	fmt.Fprintf(&b, "  Disk read bytes: %d\n", e.Resources.DiskReadBytes)
	fmt.Fprintf(&b, "  Write bytes: %d\n", e.Resources.WriteBytes)
	if e.RestorePreamble != nil && e.RestorePreamble.Required {
		fmt.Fprintf(&b, "Restore preamble: required (min resource fee %d stroops)\n", e.RestorePreamble.MinResourceFee)
	} else {
		fmt.Fprintf(&b, "Restore preamble: not required\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// DiagnoseSimulationError analyses a simulateTransaction error string and
// returns its root-cause diagnosis. Matching is case-insensitive substring
// matching over the known Soroban failure vocabulary, so it stays useful as
// RPC wording evolves: unrecognised errors yield KindUnknown rather than an
// error return. An empty error means success.
//
// The function is purely local: no network, no clock, no environment.
func diagnoseSimulationError(errMsg string) (*simulationDiagnosis, error) {
	trimmed := strings.TrimSpace(errMsg)
	if trimmed == "" {
		return &simulationDiagnosis{
			Success: true,
			Kind:    simulationKindSuccess,
			Summary: "Simulation succeeded with no reported error.",
		}, nil
	}
	lower := strings.ToLower(trimmed)
	kind := classifySimulationError(lower)
	d := &simulationDiagnosis{
		Success: false,
		Kind:    kind,
		Detail:  trimmed,
	}
	d.Summary, d.Hint = simulationSummaryHint(kind, trimmed)
	return d, nil
}

// DiagnoseSimulationResponse diagnoses a full simulation response, preferring
// structured fields (missing keys, resource counters) over error-text
// matching when both are present.
func DiagnoseSimulationResponse(resp *SimulationResponse) (*simulationDiagnosis, error) {
	if resp == nil {
		return nil, fmt.Errorf("%w: cannot diagnose nil simulation response", ErrInvalidArgument)
	}
	if strings.TrimSpace(resp.Error) == "" && len(resp.MissingKeys) == 0 {
		// Resource counters alone can still prove exhaustion even when the
		// error string is absent (some RPC versions omit it).
		if resp.CPUInstructionsLimit > 0 && resp.CPUInstructionsUsed > resp.CPUInstructionsLimit {
			d := &simulationDiagnosis{Success: false, Kind: simulationKindCPUExceeded}
			d.Summary, d.Hint = simulationSummaryHint(d.Kind, "")
			d.Detail = fmt.Sprintf("CPU instructions used %d exceed limit %d", resp.CPUInstructionsUsed, resp.CPUInstructionsLimit)
			return d, nil
		}
		if resp.MemoryBytesLimit > 0 && resp.MemoryBytesUsed > resp.MemoryBytesLimit {
			d := &simulationDiagnosis{Success: false, Kind: simulationKindMemoryExceeded}
			d.Summary, d.Hint = simulationSummaryHint(d.Kind, "")
			d.Detail = fmt.Sprintf("memory used %d bytes exceeds limit %d bytes", resp.MemoryBytesUsed, resp.MemoryBytesLimit)
			return d, nil
		}
		return &simulationDiagnosis{
			Success: true,
			Kind:    simulationKindSuccess,
			Summary: "Simulation succeeded with no reported error.",
		}, nil
	}
	d, err := diagnoseSimulationError(resp.Error)
	if err != nil {
		return nil, err
	}
	// Structured keys beat anything guessed from prose.
	if len(resp.MissingKeys) > 0 {
		d.Kind = simulationKindMissingFootprint
		d.MissingKeys = append([]string(nil), resp.MissingKeys...)
		d.Summary, d.Hint = simulationSummaryHint(d.Kind, resp.Error)
		if d.Detail == "" {
			d.Detail = strings.TrimSpace(resp.Error)
		}
	}
	// Attach resource detail when the counters are populated.
	if d.Kind == simulationKindCPUExceeded && resp.CPUInstructionsLimit > 0 {
		d.Detail = fmt.Sprintf("%s (used %d of %d CPU instructions)", detailOr(d.Detail, "CPU budget exceeded"), resp.CPUInstructionsUsed, resp.CPUInstructionsLimit)
	}
	if d.Kind == simulationKindMemoryExceeded && resp.MemoryBytesLimit > 0 {
		d.Detail = fmt.Sprintf("%s (used %d of %d memory bytes)", detailOr(d.Detail, "memory budget exceeded"), resp.MemoryBytesUsed, resp.MemoryBytesLimit)
	}
	if d.Kind == simulationKindInsufficientFee && resp.MinResourceFee > 0 {
		d.Hint = fmt.Sprintf("%s Simulation recommends at least %d stroops of refundable fee.", d.Hint, resp.MinResourceFee)
	}
	return d, nil
}

// DiagnoseMissingFootprint builds a diagnosis for explicitly listed footprint
// keys, for callers that already extracted them from an RPC payload.
func diagnoseMissingFootprint(missingKeys []string) (*simulationDiagnosis, error) {
	if len(missingKeys) == 0 {
		return nil, fmt.Errorf("%w: missing footprint diagnosis requires at least one key", ErrInvalidArgument)
	}
	d := &simulationDiagnosis{
		Success:     false,
		Kind:        simulationKindMissingFootprint,
		MissingKeys: append([]string(nil), missingKeys...),
	}
	d.Summary, d.Hint = simulationSummaryHint(d.Kind, "")
	if len(missingKeys) == 1 {
		d.Summary = fmt.Sprintf("Simulation failed: the transaction footprint is missing ledger key %s.", missingKeys[0])
	} else {
		d.Summary = fmt.Sprintf("Simulation failed: the transaction footprint is missing %d ledger keys (%s).",
			len(missingKeys), strings.Join(missingKeys, ", "))
	}
	return d, nil
}

// DiagnoseResourceExhaustion builds a CPU/memory exhaustion diagnosis from
// used and limit counters, for callers that track budgets numerically.
func diagnoseResourceExhaustion(cpuUsed, cpuLimit, memUsed, memLimit uint64) (*simulationDiagnosis, error) {
	cpuOver := cpuLimit > 0 && cpuUsed > cpuLimit
	memOver := memLimit > 0 && memUsed > memLimit
	if !cpuOver && !memOver {
		return &simulationDiagnosis{
			Success: true,
			Kind:    simulationKindSuccess,
			Summary: "Resource usage fits inside the declared budgets.",
		}, nil
	}
	// CPU is the binding constraint in practice, so report it first when both fire.
	kind := simulationKindMemoryExceeded
	if cpuOver {
		kind = simulationKindCPUExceeded
	}
	d := &simulationDiagnosis{Success: false, Kind: kind}
	d.Summary, d.Hint = simulationSummaryHint(kind, "")
	if cpuOver {
		d.Detail = fmt.Sprintf("CPU instructions used %d exceed limit %d", cpuUsed, cpuLimit)
	}
	if memOver && !cpuOver {
		d.Detail = fmt.Sprintf("memory used %d bytes exceeds limit %d bytes", memUsed, memLimit)
	}
	if cpuOver && memOver {
		d.Detail = fmt.Sprintf("CPU instructions used %d exceed limit %d; memory used %d bytes exceeds limit %d bytes",
			cpuUsed, cpuLimit, memUsed, memLimit)
	}
	return d, nil
}

func classifySimulationError(lower string) simulationKind {
	switch {
	case containsAny(lower, []string{"missing footprint", "footprint key", "key not in footprint", "unknown ledger key", "readwrite footprint", "readonly footprint"}):
		return simulationKindMissingFootprint
	case containsAny(lower, []string{"cpu", "instruction", "budget exceeded", "exceeded limit", "resource limit exceeded"}):
		// Disambiguate memory from CPU when both vocabularies appear.
		if containsAny(lower, []string{"memory", "mem ", "ram"}) && !containsAny(lower, []string{"cpu", "instruction"}) {
			return simulationKindMemoryExceeded
		}
		if containsAny(lower, []string{"memory"}) && containsAny(lower, []string{"cpu", "instruction"}) {
			// Prefer the explicitly named resource when the message names one.
			if strings.Contains(lower, "memory") && strings.Index(lower, "memory") < strings.Index(lower, "cpu") {
				return simulationKindMemoryExceeded
			}
		}
		if containsAny(lower, []string{"memory", "mem "}) {
			return simulationKindMemoryExceeded
		}
		return simulationKindCPUExceeded
	case containsAny(lower, []string{"insufficient refundable", "refundable fee", "min resource fee", "fee too small", "insufficient fee"}):
		return simulationKindInsufficientFee
	case containsAny(lower, []string{"archived", "expired entry", "frozen key", "restore footprint", "needs restore", "ttl"}):
		return simulationKindArchivedEntry
	case containsAny(lower, []string{"auth", "authorization", "signature missing", "not authorized by"}):
		// "not authorized" also appears in classic payment failures; in a
		// simulation context it still means a missing Soroban auth entry, so
		// keep the simulation-specific wording.
		return simulationKindAuthMissing
	case containsAny(lower, []string{"trapped", "panic", "contract error", "scerror", "host error", "abort"}):
		return simulationKindContractTrapped
	case containsAny(lower, []string{"malformed", "invalid input", "invalid footprint", "parse error", "bad request", "invalid"}):
		return simulationKindInvalidInput
	default:
		return simulationKindUnknown
	}
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func simulationSummaryHint(kind simulationKind, errMsg string) (summary, hint string) {
	errSuffix := ""
	if trimmed := strings.TrimSpace(errMsg); trimmed != "" {
		// Keep the raw text available in prose without letting a huge RPC blob dominate.
		if len(trimmed) > 220 {
			trimmed = trimmed[:220] + "..."
		}
		errSuffix = " RPC reported: " + trimmed
	}
	switch kind {
	case simulationKindMissingFootprint:
		return "Simulation failed: the transaction footprint omits ledger keys the contract needs." + errSuffix,
			"Re-run simulation and use the footprint it returns verbatim; do not hand-edit readOnly/readWrite keys. Every key the contract reads or writes must be listed."
	case simulationKindCPUExceeded:
		return "Simulation failed: the contract exceeded its declared CPU (instruction) budget." + errSuffix,
			"Raise the CPU instructions in the Soroban resource declaration, starting from the simulation's recommended values with headroom. If the cost keeps growing, the contract loop itself needs optimisation."
	case simulationKindMemoryExceeded:
		return "Simulation failed: the contract exceeded its declared memory budget." + errSuffix,
			"Raise the memory bytes in the Soroban resource declaration from the simulation's recommended values. Persistently high usage means the contract holds too much state per call."
	case simulationKindInsufficientFee:
		return "Simulation failed: the refundable fee cannot cover rent and events." + errSuffix,
			"Raise the refundable resource fee. Simulation reports the minimum required amount; add headroom for ledger growth."
	case simulationKindArchivedEntry:
		return "Simulation failed: the footprint touches an archived (expired) ledger entry." + errSuffix,
			"Restore the entry with a restore-footprint operation before simulating again, or extend its TTL with extend-footprint-TTL."
	case simulationKindAuthMissing:
		return "Simulation failed: required Soroban authorization entries are missing." + errSuffix,
			"Collect the missing auth entries (sign the authorizeEntry payloads with the invoking accounts) and resubmit them with the transaction."
	case simulationKindContractTrapped:
		return "Simulation failed inside the contract itself: it panicked or returned an error." + errSuffix,
			"This is a contract bug or a bad argument, not a resource problem. Read the diagnostic events and the panic string, then fix the call or the contract."
	case simulationKindInvalidInput:
		return "Simulation rejected the request as malformed." + errSuffix,
			"Validate the transaction envelope and the simulation request fields against the RPC schema before retrying."
	default:
		return "Simulation failed with an unrecognised error." + errSuffix,
			"Search the raw error text and re-run simulation with verbose logging; the RPC vocabulary may be newer than this build of lens."
	}
}

func detailOr(detail, fallback string) string {
	if strings.TrimSpace(detail) != "" {
		return detail
	}
	return fallback
}
