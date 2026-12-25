package lens

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// EnrichOptions configures how decoded XDR values are enriched with
// human-readable notes. Zero-value fields use the protocol defaults.
type EnrichOptions struct {
	// LedgerCloseInterval is the target time between ledger closes used to
	// convert ledger counts and TTLs into approximate wall-clock durations.
	// When zero or negative, LedgerCloseInterval (5s) is used unless an SCP
	// timing setting is present in the decoded value.
	LedgerCloseInterval time.Duration
}

type enrichOptionsKey struct{}

// WithEnrichOptions returns a copy of ctx carrying opts for enrichment during
// DecodeContext, DecodeAsContext and DetectContext.
func WithEnrichOptions(ctx context.Context, opts EnrichOptions) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, enrichOptionsKey{}, opts)
}

// EnrichOptionsFromContext returns the EnrichOptions attached to ctx, or the
// zero value (defaults) if none are set.
func EnrichOptionsFromContext(ctx context.Context) EnrichOptions {
	if ctx == nil {
		return EnrichOptions{}
	}
	if opts, ok := ctx.Value(enrichOptionsKey{}).(EnrichOptions); ok {
		return opts
	}
	return EnrichOptions{}
}

// effectiveLedgerCloseInterval returns the configured ledger close interval,
// falling back to the protocol default LedgerCloseInterval (5s) when unset.
func (o EnrichOptions) effectiveLedgerCloseInterval() time.Duration {
	if o.LedgerCloseInterval > 0 {
		return o.LedgerCloseInterval
	}
	return LedgerCloseInterval
}

// Soroban's state archival keeps the live ledger bounded by giving every
// contract entry a time to live. A TTLEntry records when the entry it belongs
// to expires; a TTL ledger key identifies that record; and the eviction
// iterator is the cursor validators use to walk the bucket list looking for
// entries whose TTL has run out. All three are plain numbers and hashes on
// the wire, so the useful human rendering is naming what the numbers mean.
func init() {
	// A TTL is a ledger sequence, not a duration: rendering the field as the
	// absolute ledger it points at answers "when does this expire" directly.
	fieldNotesWithOptions["LiveUntilLedgerSeq"] = liveUntilLedgerNoteWithOptions
	nodeHooks[reflect.TypeOf(xdr.TtlEntry{})] = enrichTtlEntry
	nodeHooks[reflect.TypeOf(xdr.LedgerKeyTtl{})] = enrichTtlEntry
	nodeHooks[reflect.TypeOf(xdr.LedgerCloseMetaV1{})] = enrichEvictionMeta
	nodeHooks[reflect.TypeOf(xdr.LedgerCloseMetaV2{})] = enrichEvictionMeta

	nodeHooks[reflect.TypeOf(xdr.SorobanTransactionData{})] = enrichSorobanTransactionData
	nodeHooks[reflect.TypeOf(xdr.SorobanTransactionDataExt{})] = enrichSorobanTransactionDataExt
}

// LedgerCloseInterval is the protocol's target time between ledger closes.
// Estimates derived from it are approximate: observed Mainnet closes average
// slightly above the target, and the interval has been lowered by protocol
// upgrades, so the mark is labelled as an estimate wherever it is rendered.
const LedgerCloseInterval = 5 * time.Second

// ttlReferenceLedgerSeq and ttlReferenceCloseTime anchor TTL estimates to a
// recorded Mainnet observation: ledger 64,990,097 closed at
// 2026-10-17T11:24:27Z. Both are constants so the estimate is deterministic
// and computed without network access; refresh them only with fresh Horizon
// data, accepting that tests assert on the derived dates.
const ttlReferenceLedgerSeq uint32 = 64_990_097

var ttlReferenceCloseTime = time.Date(2026, time.October, 17, 11, 24, 27, 0, time.UTC)

// TTLExpiryAtWithInterval estimates the close time of liveUntilLedgerSeq given
// a reference ledger, its close time, and the ledger close interval. When
// interval <= 0, LedgerCloseInterval (5s) is used.
func TTLExpiryAtWithInterval(referenceLedgerSeq, liveUntilLedgerSeq uint32, referenceCloseTime time.Time, interval time.Duration) (time.Time, bool) {
	if liveUntilLedgerSeq == 0 || referenceCloseTime.IsZero() {
		return time.Time{}, false
	}
	if interval <= 0 {
		interval = LedgerCloseInterval
	}
	delta := int64(liveUntilLedgerSeq) - int64(referenceLedgerSeq)
	// Float64 seconds arithmetic avoids int64 nanosecond Duration overflow for
	// large uint32 ledger deltas while supporting sub-second intervals (e.g. 2500ms).
	seconds := int64(math.Round(float64(delta) * interval.Seconds()))
	return time.Unix(referenceCloseTime.Unix()+seconds, 0).UTC(), true
}

// TTLExpiryAt estimates the close time of liveUntilLedgerSeq given a reference
// ledger and the time that ledger closed. Ledger sequences advance by the
// target interval, so the offset from the reference is
// (liveUntilLedgerSeq - referenceLedgerSeq) * LedgerCloseInterval.
//
// The estimate drifts from wall-clock time as the reference ages, so callers
// should pass a reference they know is recent — EstimateTTLExpiry uses a
// recorded Mainnet one. A zero liveUntilLedgerSeq means the entry has already
// expired and has no future expiry to estimate; ok is false then.
func TTLExpiryAt(referenceLedgerSeq, liveUntilLedgerSeq uint32, referenceCloseTime time.Time) (time.Time, bool) {
	return TTLExpiryAtWithInterval(referenceLedgerSeq, liveUntilLedgerSeq, referenceCloseTime, LedgerCloseInterval)
}

// EstimateTTLExpiryWithInterval estimates when an entry that is live through
// liveUntilLedgerSeq expires, using the Mainnet reference ledger close and the
// given ledger close interval.
func EstimateTTLExpiryWithInterval(liveUntilLedgerSeq uint32, interval time.Duration) (time.Time, bool) {
	return TTLExpiryAtWithInterval(ttlReferenceLedgerSeq, liveUntilLedgerSeq, ttlReferenceCloseTime, interval)
}

// EstimateTTLExpiry estimates when an entry that is live through
// liveUntilLedgerSeq expires, using the Mainnet reference ledger close
// recorded in this package. It is offline and deterministic; the result is an
// estimate because real close intervals vary around the target.
func EstimateTTLExpiry(liveUntilLedgerSeq uint32) (time.Time, bool) {
	return EstimateTTLExpiryWithInterval(liveUntilLedgerSeq, LedgerCloseInterval)
}

// FormatTtlRemainingWithInterval formats the remaining life of a Soroban entry
// relative to currentLedger using the given ledger close interval. When
// interval <= 0, LedgerCloseInterval (5s) is used.
func FormatTtlRemainingWithInterval(liveUntil uint32, currentLedger uint32, interval time.Duration) string {
	if liveUntil == 0 || liveUntil <= currentLedger {
		return "EXPIRED / ARCHIVED"
	}
	if interval <= 0 {
		interval = LedgerCloseInterval
	}
	remaining := liveUntil - currentLedger
	totalSeconds := float64(remaining) * interval.Seconds()
	days := totalSeconds / (24 * 3600)
	if days >= 1 {
		return fmt.Sprintf("~%.0f days remaining (%s ledgers)", days, formatCount(remaining))
	}
	hours := totalSeconds / 3600
	if hours >= 1 {
		return fmt.Sprintf("~%.0f hours remaining (%s ledgers)", hours, formatCount(remaining))
	}
	minutes := totalSeconds / 60
	return fmt.Sprintf("~%.0f minutes remaining (%s ledgers)", minutes, formatCount(remaining))
}

// FormatTtlRemaining formats the remaining life of a Soroban entry relative to
// the current ledger sequence. It returns a string of the form
// "~N days remaining (K ledgers)" when the entry is still live, or
// "EXPIRED / ARCHIVED" when liveUntil <= currentLedger. The duration estimate
// uses LedgerCloseInterval (5 s per ledger) and is explicitly labelled as
// approximate.
func FormatTtlRemaining(liveUntil uint32, currentLedger uint32) string {
	return FormatTtlRemainingWithInterval(liveUntil, currentLedger, LedgerCloseInterval)
}

// formatCount formats an integer with comma thousands separators.
func formatCount(n uint32) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b []byte
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b = append(b, ',')
		}
		b = append(b, byte(c))
	}
	return string(b)
}

// liveUntilLedgerNote renders the TTL field as an expiry in ledger terms plus
// the estimated date that ledger closes. The entry is live through the named
// ledger, so it expires once the ledger sequence passes it. A TTL of zero
// means the entry has already expired — archived if persistent, deleted
// forever if temporary — and has no future date to estimate.
func liveUntilLedgerNote(rv reflect.Value) (string, bool) {
	return liveUntilLedgerNoteWithOptions(rv, EnrichOptions{})
}

func liveUntilLedgerNoteWithOptions(rv reflect.Value, opts EnrichOptions) (string, bool) {
	v, ok := rv.Interface().(xdr.Uint32)
	if !ok {
		return "", false
	}
	if v == 0 {
		return "already expired (evict at next close)", true
	}
	note := fmt.Sprintf("live through ledger %d", uint64(v))
	if expiry, ok := EstimateTTLExpiryWithInterval(uint32(v), opts.effectiveLedgerCloseInterval()); ok {
		note += fmt.Sprintf(" (~%s)", expiry.Format(time.RFC3339))
	}
	return note, true
}

// archivedFootprintIndices returns the read-write footprint indices listed in
// SorobanTransactionDataExt for automatic restoration. It returns nil for the
// default extension (V=0), a nil ResourceExt, or an empty list.
func archivedFootprintIndices(data *xdr.SorobanTransactionData) []xdr.Uint32 {
	if data == nil || data.Ext.V != 1 || data.Ext.ResourceExt == nil {
		return nil
	}
	return data.Ext.ResourceExt.ArchivedSorobanEntries
}

// archivedFootprintKeyLabel names the read-write footprint entry at idx,
// falling back to the index when it is out of range or has no known label.
func archivedFootprintKeyLabel(data *xdr.SorobanTransactionData, idx xdr.Uint32) string {
	if data == nil {
		return fmt.Sprintf("read-write footprint index %d", idx)
	}
	keys := data.Resources.Footprint.ReadWrite
	if uint64(idx) >= uint64(len(keys)) {
		return fmt.Sprintf("read-write footprint index %d (outside %d-key footprint)", idx, len(keys))
	}
	key := keys[idx]
	if label, ok := ledgerKeySummary(key); ok && label != "" {
		return label
	}
	if label := footprintKeyNote(key); label != "" {
		return label
	}
	return fmt.Sprintf("read-write footprint index %d", idx)
}

// enrichSorobanTransactionData annotates a Soroban resource declaration whose
// Protocol 23 extension auto-restores archived entries. It resolves each
// index against the read-write footprint so the tree names the restored keys
// and states the rent consequence.
func enrichSorobanTransactionData(n *Node, v any) {
	data, ok := v.(xdr.SorobanTransactionData)
	if !ok {
		return
	}
	indices := archivedFootprintIndices(&data)
	if len(indices) == 0 {
		return
	}
	n.Note = fmt.Sprintf("auto-restores %d archived footprint entry(ies); each restoration costs rent", len(indices))
	list := n.Find("Ext.ResourceExt.ArchivedSorobanEntries")
	if list == nil {
		return
	}
	for i, child := range list.Children {
		if i >= len(indices) {
			break
		}
		child.Note = fmt.Sprintf("auto-restores %s (costs rent)", archivedFootprintKeyLabel(&data, indices[i]))
	}
}

// enrichSorobanTransactionDataExt annotates the extension union itself, which
// is also useful when SorobanTransactionDataExt is decoded standalone without
// its enclosing footprint. Full key names are resolved by the parent hook.
func enrichSorobanTransactionDataExt(n *Node, v any) {
	ext, ok := v.(xdr.SorobanTransactionDataExt)
	if !ok || ext.V != 1 || ext.ResourceExt == nil {
		return
	}
	entries := ext.ResourceExt.ArchivedSorobanEntries
	if len(entries) == 0 {
		return
	}
	n.Note = fmt.Sprintf("auto-restores %d archived footprint entry(ies); each restoration costs rent", len(entries))
	resourceExt := n.Child("ResourceExt")
	if resourceExt == nil {
		return
	}
	list := resourceExt.Child("ArchivedSorobanEntries")
	if list == nil {
		return
	}
	for i, child := range list.Children {
		if i >= len(entries) {
			break
		}
		child.Note = fmt.Sprintf("auto-restores read-write footprint entry [%d] (costs rent)", entries[i])
	}
}

// enrichTtlEntry annotates a TTL record's KeyHash leaf. The hash is the
// SHA-256 of the tracked entry's LedgerKey. Every TTL entry tracks contract
// code or contract data, but which of the two — and whether contract data is
// persistent or temporary — is not recoverable from the record, so the
// annotation names the set instead of guessing a specific storage type.
func enrichTtlEntry(n *Node, v any) {
	switch entry := v.(type) {
	case xdr.TtlEntry:
		ttlKeyHashNote(n, entry.KeyHash)
	case xdr.LedgerKeyTtl:
		ttlKeyHashNote(n, entry.KeyHash)
	}
}

// LedgerToDurationWithInterval converts a count of ledgers to its estimated
// wall-clock duration based on interval. When interval <= 0,
// LedgerCloseInterval (5s) is used. Values that would overflow time.Duration
// clamp to math.MaxInt64.
func LedgerToDurationWithInterval(ledgers uint32, interval time.Duration) time.Duration {
	if interval <= 0 {
		interval = LedgerCloseInterval
	}
	ns := float64(ledgers) * float64(interval)
	if ns >= float64(math.MaxInt64) {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(math.Round(ns))
}

// LedgerToDuration converts a count of ledgers to its estimated wall-clock
// duration based on the target LedgerCloseInterval.
func LedgerToDuration(ledgers uint32) time.Duration {
	return LedgerToDurationWithInterval(ledgers, LedgerCloseInterval)
}

// TTLDeltaNoteWithInterval computes the signed ledger delta between two
// LiveUntilLedgerSeq values using the given ledger close interval.
func TTLDeltaNoteWithInterval(before, after any, interval time.Duration) string {
	bv, okB := toLedgerSeq(before)
	av, okA := toLedgerSeq(after)
	if !okB || !okA {
		return ""
	}
	delta := int64(av) - int64(bv)
	if delta == 0 {
		return ""
	}
	absDelta := delta
	if absDelta < 0 {
		absDelta = -absDelta
	}
	dur := LedgerToDurationWithInterval(uint32(absDelta), interval)
	sign := "+"
	if delta < 0 {
		sign = ""
	}
	return fmt.Sprintf("%s%d ledgers (~%s)", sign, delta, formatLedgerDuration(dur))
}

// TTLDeltaNote computes the signed ledger delta between two LiveUntilLedgerSeq
// values and returns a short human-readable annotation such as
// "+17280 ledgers (~24h)" or "-100 ledgers (~8m20s)".
// It returns the empty string when the values cannot be interpreted as ledger
// sequence numbers or when the delta is zero.
func TTLDeltaNote(before, after any) string {
	return TTLDeltaNoteWithInterval(before, after, LedgerCloseInterval)
}

// toLedgerSeq extracts a uint32 ledger sequence from common value types
// produced by the XDR walker.
func toLedgerSeq(v any) (uint32, bool) {
	switch val := v.(type) {
	case xdr.Uint32:
		return uint32(val), true
	case uint32:
		return val, true
	default:
		f, ok := asNumber(v)
		if !ok || f < 0 || f > math.MaxUint32 || math.Floor(f) != f {
			return 0, false
		}
		return uint32(f), true
	}
}

// formatLedgerDuration renders a duration in a compact human-readable form.
func formatLedgerDuration(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%.0fs", d.Seconds())
	}
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	s := int(d.Seconds()) % 60
	switch {
	case h == 0 && s == 0:
		return fmt.Sprintf("%dm", m)
	case h == 0:
		return fmt.Sprintf("%dm%ds", m, s)
	case m == 0 && s == 0:
		return fmt.Sprintf("%dh", h)
	case s == 0:
		return fmt.Sprintf("%dh%dm", h, m)
	default:
		return fmt.Sprintf("%dh%dm%ds", h, m, s)
	}
}

// ttlKeyHashNote gives the hash a hex string value — the walker's default for
// a Hash is a byte-array dump — plus a note naming what the hash identifies.
func ttlKeyHashNote(n *Node, hash xdr.Hash) {
	kh := n.Child("KeyHash")
	if kh == nil {
		return
	}
	kh.Value = hash.HexString()
	kh.Note = "state archival key hash: contract code or contract data"
}

// enrichEvictionMeta adds the eviction summary to a LedgerCloseMeta V1 or V2
// node and annotates each evicted key with its entry kind and, where it has
// one, its contract address. The summary is prepended so it appears at the
// top of the meta output; the wire fields are left untouched.
func enrichEvictionMeta(n *Node, v any) {
	var keys []xdr.LedgerKey
	switch meta := v.(type) {
	case xdr.LedgerCloseMetaV1:
		keys = meta.EvictedKeys
	case xdr.LedgerCloseMetaV2:
		keys = meta.EvictedKeys
	default:
		return
	}
	if len(keys) == 0 {
		return
	}
	if list := n.Child("EvictedKeys"); list != nil {
		for i, key := range keys {
			if i >= len(list.Children) {
				break
			}
			if list.Children[i].Note == "" {
				list.Children[i].Note = footprintKeyNote(key)
			}
		}
	}
	summary := &Node{
		Name:  "EvictionSummary",
		Kind:  KindScalar,
		Value: evictionSummary(keys),
	}
	n.Children = append([]*Node{summary}, n.Children...)
}

// evictionSummary counts evicted keys by entry type. Contract data and
// contract code come first because they are the Soroban state the archival
// mechanism exists to evict; any other ledger key type follows in name order.
func evictionSummary(keys []xdr.LedgerKey) string {
	counts := make(map[string]int, len(keys))
	for _, key := range keys {
		counts[ledgerKeyKindName(key)]++
	}
	parts := []string{
		fmt.Sprintf("%d contract data", counts["contract data"]),
		fmt.Sprintf("%d contract code", counts["contract code"]),
	}
	others := make([]string, 0, len(counts))
	for kind := range counts {
		if kind != "contract data" && kind != "contract code" {
			others = append(others, kind)
		}
	}
	sort.Strings(others)
	for _, kind := range others {
		parts = append(parts, fmt.Sprintf("%d %s", counts[kind], kind))
	}
	return fmt.Sprintf("%d keys evicted (%s)", len(keys), strings.Join(parts, ", "))
}

// DiagnoseStateArchivalOp explains a failed extend_footprint_ttl or
// restore_footprint operation. opType accepts the operation's snake_case name
// or its XDR constant, and code accepts a short result code or its XDR
// constant. It returns an empty string when the operation type is not a state
// archival one, the code does not belong to it, or the code is a success.
func DiagnoseStateArchivalOp(opType string, extendTo uint32, code string) string {
	r, ok := stateArchivalReason(code)
	if !ok || r.Success {
		return ""
	}
	name := strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(strings.TrimSpace(opType)))
	switch strings.TrimPrefix(name, "operationtype") {
	case "extendfootprintttl":
		if !strings.HasPrefix(r.Constant, "ExtendFootprintTtlResultCode") {
			return ""
		}
		return reasonDiagnosisText(deepenExtendFootprintTtlFailure(xdr.ExtendFootprintTtlOp{ExtendTo: xdr.Uint32(extendTo)}, r))
	case "restorefootprint":
		if !strings.HasPrefix(r.Constant, "RestoreFootprintResultCode") {
			return ""
		}
		return reasonDiagnosisText(deepenRestoreFootprintFailure(xdr.RestoreFootprintOp{}, r))
	}
	return ""
}

// stateArchivalReason resolves a short result code or XDR constant name.
func stateArchivalReason(code string) (Reason, bool) {
	if r, ok := ReasonByCode(code); ok {
		return r, true
	}
	if _, ok := reasons[code]; ok {
		return ExplainCode(code), true
	}
	return Reason{}, false
}

// extendFootprintMalformedDiagnosis lists what stellar-core validates before
// applying extend_footprint_ttl. Archived entries are not among those checks:
// they are skipped when the operation applies, as are entries that already live
// long enough, so the hint separates live state from archived state.
func extendFootprintMalformedDiagnosis(extendTo uint32) (summary, hint string) {
	summary = fmt.Sprintf(
		"The extend-footprint-TTL operation with extendTo=%d failed validation: extendTo must be below the network's maximum entry TTL, the read-write footprint must be empty, and the read-only footprint may list only contract data and contract code keys.",
		extendTo)
	hint = "Extending only affects live entries: extendTo must reach past an entry's current live-until ledger to change it, and archived entries are skipped until RestoreFootprint brings them back."
	return summary, hint
}

// restoreFootprintMalformedDiagnosis lists what stellar-core validates before
// applying restore_footprint. Entries that are still live are skipped when the
// operation applies rather than rejected, so the hint points them at extending.
func restoreFootprintMalformedDiagnosis() (summary, hint string) {
	summary = "The restore-footprint operation failed validation: the read-only footprint must be empty and the read-write footprint may list only persistent contract data and contract code keys; temporary entries can never be restored."
	hint = "Restoring only affects archived entries, meaning persistent entries past their live-until ledger. Entries that are still live are skipped, so keep those alive with ExtendFootprintTTL instead."
	return summary, hint
}
