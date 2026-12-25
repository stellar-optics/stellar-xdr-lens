package lens

import (
	"encoding/hex"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"
)

func init() {
	// Opaque ledger keys carried by frozen/freeze-bypass config settings.
	// EncodedLedgerKey is defined as `opaque <>`, but the protocol guarantees
	// the bytes are a valid LedgerKey. Decoding them recovers the actual key
	// structure (account, trustline, offer, data, contract data, etc.) which
	// is far more useful than a 64-byte hex blob.
	registerEnricher(reflect.TypeOf(xdr.EncodedLedgerKey{}), enrichEncodedLedgerKey)

	// Ledger-count TTL fields in StateArchivalSettings. The protocol stores
	// TTLs as a ledger count; at the default 5s target close time, one ledger
	// ≈ 5 seconds. We render an approximate wall-clock duration alongside the
	// raw count so developers can immediately see the practical meaning.
	// SamplePeriod is also ledger-counted; the same note applies.
	fieldNotesWithOptions["MaxEntryTtl"] = ledgerCountNoteWithOptions
	fieldNotesWithOptions["MinTemporaryTtl"] = ledgerCountNoteWithOptions
	fieldNotesWithOptions["MinPersistentTtl"] = ledgerCountNoteWithOptions
	fieldNotesWithOptions["LiveSorobanStateSizeWindowSamplePeriod"] = ledgerCountNoteWithOptions

	fieldNotes["ContractMaxSizeBytes"] = contractMaxSizeBytesNote
	fieldNotes["ContractDataKeySizeBytes"] = contractMaxSizeBytesNote
	fieldNotes["ContractDataEntrySizeBytes"] = contractMaxSizeBytesNote
	fieldNotes["TxMemoryLimit"] = contractMaxSizeBytesNote
	fieldNotes["LedgerMaxInstructions"] = cpuInstructionsNote
	fieldNotes["TxMaxInstructions"] = cpuInstructionsNote
	fieldNotes["LedgerMaxTxCount"] = executionLanesNote
	fieldNotes["LedgerMaxTxsSizeBytes"] = contractMaxSizeBytesNote
	fieldNotes["TxMaxSizeBytes"] = contractMaxSizeBytesNote
	fieldNotes["TxMaxContractEventsSizeBytes"] = contractMaxSizeBytesNote

	nodeHooksWithOptions[reflect.TypeOf(xdr.ConfigSettingEntry{})] = decorateConfigSettingEntryWithOptions
	registerEnricher(reflect.TypeOf(xdr.ConfigSettingId(0)), enrichConfigSettingId)
	registerEnricher(reflect.TypeOf(xdr.ContractCostType(0)), enrichContractCostType)
	registerDerivedNodeFields(reflect.TypeOf(xdr.ContractCostParamEntry{}), "CostType")
}

func contractMaxSizeBytesNote(rv reflect.Value) (string, bool) {
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return "", false
		}
		rv = rv.Elem()
	}
	if v, ok := rv.Interface().(xdr.Uint32); ok {
		return formatByteSize(uint64(v)), true
	}
	return "", false
}

func cpuInstructionsNote(rv reflect.Value) (string, bool) {
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return "", false
		}
		rv = rv.Elem()
	}
	if v, ok := rv.Interface().(xdr.Int64); ok {
		return formatCPUInstructions(uint64(v)), true
	}
	return "", false
}

func executionLanesNote(rv reflect.Value) (string, bool) {
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return "", false
		}
		rv = rv.Elem()
	}
	if v, ok := rv.Interface().(xdr.Uint32); ok {
		return fmt.Sprintf("%d concurrent execution lanes", v), true
	}
	return "", false
}

// formatByteSize converts byte counts into KB / MB.
func formatByteSize(bytes uint64) string {
	switch {
	case bytes >= 1024*1024 && bytes%(1024*1024) == 0:
		return fmt.Sprintf("%d MB (%d bytes)", bytes/(1024*1024), bytes)
	case bytes >= 1024*1024:
		return fmt.Sprintf("%.2f MB (%d bytes)", float64(bytes)/float64(1024*1024), bytes)
	case bytes >= 1024 && bytes%1024 == 0:
		return fmt.Sprintf("%d KB (%d bytes)", bytes/1024, bytes)
	case bytes >= 1024:
		return fmt.Sprintf("%.2f KB (%d bytes)", float64(bytes)/1024.0, bytes)
	default:
		return fmt.Sprintf("%d bytes", bytes)
	}
}

// formatCPUInstructions converts CPU instruction counts into K / M.
func formatCPUInstructions(insns uint64) string {
	switch {
	case insns >= 1_000_000 && insns%1_000_000 == 0:
		return fmt.Sprintf("%dM CPU instructions (%d)", insns/1_000_000, insns)
	case insns >= 1_000_000:
		return fmt.Sprintf("%.2fM CPU instructions (%d)", float64(insns)/1_000_000.0, insns)
	case insns >= 1_000 && insns%1_000 == 0:
		return fmt.Sprintf("%dK CPU instructions (%d)", insns/1_000, insns)
	case insns >= 1_000:
		return fmt.Sprintf("%.2fK CPU instructions (%d)", float64(insns)/1_000.0, insns)
	default:
		return fmt.Sprintf("%d CPU instructions", insns)
	}
}

// decorateConfigSettingEntryWithOptions decorates ConfigSettingEntry nodes and
// their children with human-readable units, using opts for ledger-to-time
// conversions.
func decorateConfigSettingEntryWithOptions(n *Node, raw any, opts EnrichOptions) {
	entry, ok := raw.(xdr.ConfigSettingEntry)
	if !ok {
		return
	}

	if idNode := n.Child("ConfigSettingId"); idNode != nil {
		idNode.Note = configSettingShortName(entry.ConfigSettingId)
	}

	switch entry.ConfigSettingId {
	case xdr.ConfigSettingIdConfigSettingContractMaxSizeBytes:
		if entry.ContractMaxSizeBytes != nil {
			bytes := uint64(*entry.ContractMaxSizeBytes)
			n.Note = fmt.Sprintf("max contract size: %s", formatByteSize(bytes))
			if child := n.Child("ContractMaxSizeBytes"); child != nil {
				child.Note = formatByteSize(bytes)
			}
		}

	case xdr.ConfigSettingIdConfigSettingContractComputeV0:
		if entry.ContractCompute != nil {
			c := entry.ContractCompute
			n.Note = fmt.Sprintf("CPU: %s ledger / %s tx, Memory: %s",
				formatCPUInstructions(uint64(c.LedgerMaxInstructions)),
				formatCPUInstructions(uint64(c.TxMaxInstructions)),
				formatByteSize(uint64(c.TxMemoryLimit)),
			)
			if child := n.Child("ContractCompute"); child != nil {
				if m := child.Child("LedgerMaxInstructions"); m != nil {
					m.Note = formatCPUInstructions(uint64(c.LedgerMaxInstructions))
				}
				if m := child.Child("TxMaxInstructions"); m != nil {
					m.Note = formatCPUInstructions(uint64(c.TxMaxInstructions))
				}
				if m := child.Child("TxMemoryLimit"); m != nil {
					m.Note = formatByteSize(uint64(c.TxMemoryLimit))
				}
			}
		}

	case xdr.ConfigSettingIdConfigSettingContractLedgerCostV0:
		if entry.ContractLedgerCost != nil {
			c := entry.ContractLedgerCost
			readFeePerByte := float64(c.FeeDiskRead1Kb) / 1024.0
			writeFeePerByteLow := float64(c.RentFee1KbSorobanStateSizeLow) / 1024.0
			writeFeePerByteHigh := float64(c.RentFee1KbSorobanStateSizeHigh) / 1024.0
			n.Note = fmt.Sprintf("read fee: %.4f stroops/byte, write fee: %.4f..%.4f stroops/byte",
				readFeePerByte, writeFeePerByteLow, writeFeePerByteHigh)
			if child := n.Child("ContractLedgerCost"); child != nil {
				child.Note = fmt.Sprintf("read: %.4f stroops/byte, write: %.4f..%.4f stroops/byte",
					readFeePerByte, writeFeePerByteLow, writeFeePerByteHigh)
				if m := child.Child("FeeDiskRead1Kb"); m != nil {
					m.Note += fmt.Sprintf(" (%.4f stroops/byte)", readFeePerByte)
				}
				if m := child.Child("RentFee1KbSorobanStateSizeLow"); m != nil {
					m.Note += fmt.Sprintf(" (%.4f stroops/byte)", writeFeePerByteLow)
				}
				if m := child.Child("RentFee1KbSorobanStateSizeHigh"); m != nil {
					m.Note += fmt.Sprintf(" (%.4f stroops/byte)", writeFeePerByteHigh)
				}
				if m := child.Child("LedgerMaxDiskReadBytes"); m != nil {
					m.Note = formatByteSize(uint64(c.LedgerMaxDiskReadBytes))
				}
				if m := child.Child("LedgerMaxWriteBytes"); m != nil {
					m.Note = formatByteSize(uint64(c.LedgerMaxWriteBytes))
				}
				if m := child.Child("TxMaxDiskReadBytes"); m != nil {
					m.Note = formatByteSize(uint64(c.TxMaxDiskReadBytes))
				}
				if m := child.Child("TxMaxWriteBytes"); m != nil {
					m.Note = formatByteSize(uint64(c.TxMaxWriteBytes))
				}
			}
		}

	case xdr.ConfigSettingIdConfigSettingStateArchival:
		if entry.StateArchivalSettings != nil {
			s := entry.StateArchivalSettings
			intervalSec := opts.effectiveLedgerCloseInterval().Seconds()
			minDays := (float64(s.MinTemporaryTtl) * intervalSec) / (24 * 3600)
			maxDays := (float64(s.MaxEntryTtl) * intervalSec) / (24 * 3600)
			n.Note = fmt.Sprintf("TTL: min %.1f days (%d ledgers), max %.1f days (%d ledgers)",
				minDays, s.MinTemporaryTtl, maxDays, s.MaxEntryTtl)
			if child := n.Child("StateArchivalSettings"); child != nil {
				child.Note = fmt.Sprintf("min TTL: %.1f days (%d ledgers), max TTL: %.1f days (%d ledgers)",
					minDays, s.MinTemporaryTtl, maxDays, s.MaxEntryTtl)
			}
		}

	case xdr.ConfigSettingIdConfigSettingScpTiming:
		if entry.ContractScpTiming != nil {
			t := entry.ContractScpTiming
			target := time.Duration(t.LedgerTargetCloseTimeMilliseconds) * time.Millisecond
			nomInit := time.Duration(t.NominationTimeoutInitialMilliseconds) * time.Millisecond
			nomInc := time.Duration(t.NominationTimeoutIncrementMilliseconds) * time.Millisecond
			balInit := time.Duration(t.BallotTimeoutInitialMilliseconds) * time.Millisecond
			balInc := time.Duration(t.BallotTimeoutIncrementMilliseconds) * time.Millisecond
			n.Note = fmt.Sprintf("target ledger close time: %s (%d ms)", target, t.LedgerTargetCloseTimeMilliseconds)
			if child := n.Child("ContractScpTiming"); child != nil {
				child.Note = fmt.Sprintf("target close: %s, nomination timeout: %s +%s, ballot timeout: %s +%s",
					target, nomInit, nomInc, balInit, balInc)
				if m := child.Child("LedgerTargetCloseTimeMilliseconds"); m != nil {
					m.Note = fmt.Sprintf("%s target close time", target)
				}
				if m := child.Child("NominationTimeoutInitialMilliseconds"); m != nil {
					m.Note = nomInit.String()
				}
				if m := child.Child("NominationTimeoutIncrementMilliseconds"); m != nil {
					m.Note = nomInc.String()
				}
				if m := child.Child("BallotTimeoutInitialMilliseconds"); m != nil {
					m.Note = balInit.String()
				}
				if m := child.Child("BallotTimeoutIncrementMilliseconds"); m != nil {
					m.Note = balInc.String()
				}
			}
		}

	case xdr.ConfigSettingIdConfigSettingContractExecutionLanes:
		if entry.ContractExecutionLanes != nil {
			lanes := entry.ContractExecutionLanes.LedgerMaxTxCount
			n.Note = fmt.Sprintf("%d concurrent execution lanes", lanes)
			if child := n.Child("ContractExecutionLanes"); child != nil {
				if m := child.Child("LedgerMaxTxCount"); m != nil {
					m.Note = fmt.Sprintf("%d concurrent execution lanes", lanes)
				}
			}
		}

	case xdr.ConfigSettingIdConfigSettingContractDataKeySizeBytes:
		if entry.ContractDataKeySizeBytes != nil {
			bytes := uint64(*entry.ContractDataKeySizeBytes)
			n.Note = fmt.Sprintf("max contract data key size: %s", formatByteSize(bytes))
			if child := n.Child("ContractDataKeySizeBytes"); child != nil {
				child.Note = formatByteSize(bytes)
			}
		}

	case xdr.ConfigSettingIdConfigSettingContractDataEntrySizeBytes:
		if entry.ContractDataEntrySizeBytes != nil {
			bytes := uint64(*entry.ContractDataEntrySizeBytes)
			n.Note = fmt.Sprintf("max contract data entry size: %s", formatByteSize(bytes))
			if child := n.Child("ContractDataEntrySizeBytes"); child != nil {
				child.Note = formatByteSize(bytes)
			}
		}

	case xdr.ConfigSettingIdConfigSettingContractBandwidthV0:
		if entry.ContractBandwidth != nil {
			b := entry.ContractBandwidth
			n.Note = fmt.Sprintf("bandwidth: %s ledger / %s tx",
				formatByteSize(uint64(b.LedgerMaxTxsSizeBytes)),
				formatByteSize(uint64(b.TxMaxSizeBytes)))
			if child := n.Child("ContractBandwidth"); child != nil {
				if m := child.Child("LedgerMaxTxsSizeBytes"); m != nil {
					m.Note = formatByteSize(uint64(b.LedgerMaxTxsSizeBytes))
				}
				if m := child.Child("TxMaxSizeBytes"); m != nil {
					m.Note = formatByteSize(uint64(b.TxMaxSizeBytes))
				}
			}
		}

	case xdr.ConfigSettingIdConfigSettingContractEventsV0:
		if entry.ContractEvents != nil {
			e := entry.ContractEvents
			n.Note = fmt.Sprintf("max events size: %s", formatByteSize(uint64(e.TxMaxContractEventsSizeBytes)))
			if child := n.Child("ContractEvents"); child != nil {
				if m := child.Child("TxMaxContractEventsSizeBytes"); m != nil {
					m.Note = formatByteSize(uint64(e.TxMaxContractEventsSizeBytes))
				}
			}
		}

	case xdr.ConfigSettingIdConfigSettingContractCostParamsCpuInstructions:
		decorateContractCostParams(n, "ContractCostParamsCpuInsns", entry.ContractCostParamsCpuInsns, "CPU instructions")

	case xdr.ConfigSettingIdConfigSettingContractCostParamsMemoryBytes:
		decorateContractCostParams(n, "ContractCostParamsMemBytes", entry.ContractCostParamsMemBytes, "memory bytes")
	}
}

// decorateContractCostParams names each cost parameter entry by its position,
// which the protocol defines as the ContractCostType enum value. The name is
// added as a derived CostType field so tree, JSON and diff output all show
// which operation the const/linear terms price.
func decorateContractCostParams(n *Node, field string, params *xdr.ContractCostParams, kind string) {
	if params == nil {
		return
	}
	n.Note = fmt.Sprintf("contract cost parameters for %s: %d cost type(s)", kind, len(*params))
	list := n.Child(field)
	if list == nil {
		return
	}
	list.Note = fmt.Sprintf("%d entries indexed by ContractCostType", len(*params))
	for i, child := range list.Children {
		if i >= len(*params) {
			break
		}
		costType := xdr.ContractCostType(i)
		child.Children = append(child.Children, &Node{
			Name:  "CostType",
			Kind:  KindScalar,
			Value: contractCostTypeName(costType),
			Note:  costType.String(),
		})
	}
}

// enrichContractCostType renders a ContractCostType enum as its constant name
// plus a short human-friendly label, e.g.
// "ContractCostTypeBls12381Pairing (BLS12-381 pairing)".
func enrichContractCostType(rv reflect.Value) (string, any, bool) {
	id, ok := rv.Interface().(xdr.ContractCostType)
	if !ok {
		return "", nil, false
	}
	return id.String(), contractCostTypeName(id), true
}

// contractCostTypeName maps every ContractCostType enum value to a short
// human-readable name, including the Protocol 23 BLS12-381 and BN254 crypto
// cost types.
func contractCostTypeName(id xdr.ContractCostType) string {
	switch id {
	case xdr.ContractCostTypeWasmInsnExec:
		return "WASM instruction execution"
	case xdr.ContractCostTypeMemAlloc:
		return "memory allocation"
	case xdr.ContractCostTypeMemCpy:
		return "memory copy"
	case xdr.ContractCostTypeMemCmp:
		return "memory compare"
	case xdr.ContractCostTypeDispatchHostFunction:
		return "host function dispatch"
	case xdr.ContractCostTypeVisitObject:
		return "host object visit"
	case xdr.ContractCostTypeValSer:
		return "value serialization"
	case xdr.ContractCostTypeValDeser:
		return "value deserialization"
	case xdr.ContractCostTypeComputeSha256Hash:
		return "SHA-256 hash"
	case xdr.ContractCostTypeComputeEd25519PubKey:
		return "Ed25519 public key derivation"
	case xdr.ContractCostTypeVerifyEd25519Sig:
		return "Ed25519 signature verification"
	case xdr.ContractCostTypeVmInstantiation:
		return "WASM VM instantiation"
	case xdr.ContractCostTypeVmCachedInstantiation:
		return "cached WASM VM instantiation"
	case xdr.ContractCostTypeInvokeVmFunction:
		return "WASM function invocation"
	case xdr.ContractCostTypeComputeKeccak256Hash:
		return "Keccak-256 hash"
	case xdr.ContractCostTypeDecodeEcdsaCurve256Sig:
		return "ECDSA secp256r1 signature decode"
	case xdr.ContractCostTypeRecoverEcdsaSecp256k1Key:
		return "ECDSA secp256k1 key recovery"
	case xdr.ContractCostTypeInt256AddSub:
		return "256-bit integer add/subtract"
	case xdr.ContractCostTypeInt256Mul:
		return "256-bit integer multiply"
	case xdr.ContractCostTypeInt256Div:
		return "256-bit integer divide"
	case xdr.ContractCostTypeInt256Pow:
		return "256-bit integer exponentiation"
	case xdr.ContractCostTypeInt256Shift:
		return "256-bit integer shift"
	case xdr.ContractCostTypeChaCha20DrawBytes:
		return "ChaCha20 byte stream"
	case xdr.ContractCostTypeParseWasmInstructions:
		return "WASM parse: instructions"
	case xdr.ContractCostTypeParseWasmFunctions:
		return "WASM parse: functions"
	case xdr.ContractCostTypeParseWasmGlobals:
		return "WASM parse: globals"
	case xdr.ContractCostTypeParseWasmTableEntries:
		return "WASM parse: table entries"
	case xdr.ContractCostTypeParseWasmTypes:
		return "WASM parse: types"
	case xdr.ContractCostTypeParseWasmDataSegments:
		return "WASM parse: data segments"
	case xdr.ContractCostTypeParseWasmElemSegments:
		return "WASM parse: element segments"
	case xdr.ContractCostTypeParseWasmImports:
		return "WASM parse: imports"
	case xdr.ContractCostTypeParseWasmExports:
		return "WASM parse: exports"
	case xdr.ContractCostTypeParseWasmDataSegmentBytes:
		return "WASM parse: data segment bytes"
	case xdr.ContractCostTypeInstantiateWasmInstructions:
		return "WASM instantiate: instructions"
	case xdr.ContractCostTypeInstantiateWasmFunctions:
		return "WASM instantiate: functions"
	case xdr.ContractCostTypeInstantiateWasmGlobals:
		return "WASM instantiate: globals"
	case xdr.ContractCostTypeInstantiateWasmTableEntries:
		return "WASM instantiate: table entries"
	case xdr.ContractCostTypeInstantiateWasmTypes:
		return "WASM instantiate: types"
	case xdr.ContractCostTypeInstantiateWasmDataSegments:
		return "WASM instantiate: data segments"
	case xdr.ContractCostTypeInstantiateWasmElemSegments:
		return "WASM instantiate: element segments"
	case xdr.ContractCostTypeInstantiateWasmImports:
		return "WASM instantiate: imports"
	case xdr.ContractCostTypeInstantiateWasmExports:
		return "WASM instantiate: exports"
	case xdr.ContractCostTypeInstantiateWasmDataSegmentBytes:
		return "WASM instantiate: data segment bytes"
	case xdr.ContractCostTypeSec1DecodePointUncompressed:
		return "SEC1 uncompressed point decode"
	case xdr.ContractCostTypeVerifyEcdsaSecp256r1Sig:
		return "ECDSA secp256r1 signature verification"
	case xdr.ContractCostTypeBls12381EncodeFp:
		return "BLS12-381 Fp encoding"
	case xdr.ContractCostTypeBls12381DecodeFp:
		return "BLS12-381 Fp decoding"
	case xdr.ContractCostTypeBls12381G1CheckPointOnCurve:
		return "BLS12-381 G1 point-on-curve check"
	case xdr.ContractCostTypeBls12381G1CheckPointInSubgroup:
		return "BLS12-381 G1 subgroup check"
	case xdr.ContractCostTypeBls12381G2CheckPointOnCurve:
		return "BLS12-381 G2 point-on-curve check"
	case xdr.ContractCostTypeBls12381G2CheckPointInSubgroup:
		return "BLS12-381 G2 subgroup check"
	case xdr.ContractCostTypeBls12381G1ProjectiveToAffine:
		return "BLS12-381 G1 projective-to-affine"
	case xdr.ContractCostTypeBls12381G2ProjectiveToAffine:
		return "BLS12-381 G2 projective-to-affine"
	case xdr.ContractCostTypeBls12381G1Add:
		return "BLS12-381 G1 addition"
	case xdr.ContractCostTypeBls12381G1Mul:
		return "BLS12-381 G1 multiplication"
	case xdr.ContractCostTypeBls12381G1Msm:
		return "BLS12-381 G1 multi-scalar multiplication"
	case xdr.ContractCostTypeBls12381MapFpToG1:
		return "BLS12-381 map Fp to G1"
	case xdr.ContractCostTypeBls12381HashToG1:
		return "BLS12-381 hash to G1"
	case xdr.ContractCostTypeBls12381G2Add:
		return "BLS12-381 G2 addition"
	case xdr.ContractCostTypeBls12381G2Mul:
		return "BLS12-381 G2 multiplication"
	case xdr.ContractCostTypeBls12381G2Msm:
		return "BLS12-381 G2 multi-scalar multiplication"
	case xdr.ContractCostTypeBls12381MapFp2ToG2:
		return "BLS12-381 map Fp2 to G2"
	case xdr.ContractCostTypeBls12381HashToG2:
		return "BLS12-381 hash to G2"
	case xdr.ContractCostTypeBls12381Pairing:
		return "BLS12-381 pairing"
	case xdr.ContractCostTypeBls12381FrFromU256:
		return "BLS12-381 scalar from uint256"
	case xdr.ContractCostTypeBls12381FrToU256:
		return "BLS12-381 scalar to uint256"
	case xdr.ContractCostTypeBls12381FrAddSub:
		return "BLS12-381 scalar add/subtract"
	case xdr.ContractCostTypeBls12381FrMul:
		return "BLS12-381 scalar multiply"
	case xdr.ContractCostTypeBls12381FrPow:
		return "BLS12-381 scalar exponentiation"
	case xdr.ContractCostTypeBls12381FrInv:
		return "BLS12-381 scalar inversion"
	case xdr.ContractCostTypeBn254EncodeFp:
		return "BN254 Fp encoding"
	case xdr.ContractCostTypeBn254DecodeFp:
		return "BN254 Fp decoding"
	case xdr.ContractCostTypeBn254G1CheckPointOnCurve:
		return "BN254 G1 point-on-curve check"
	case xdr.ContractCostTypeBn254G2CheckPointOnCurve:
		return "BN254 G2 point-on-curve check"
	case xdr.ContractCostTypeBn254G2CheckPointInSubgroup:
		return "BN254 G2 subgroup check"
	case xdr.ContractCostTypeBn254G1ProjectiveToAffine:
		return "BN254 G1 projective-to-affine"
	case xdr.ContractCostTypeBn254G1Add:
		return "BN254 G1 addition"
	case xdr.ContractCostTypeBn254G1Mul:
		return "BN254 G1 multiplication"
	case xdr.ContractCostTypeBn254Pairing:
		return "BN254 pairing"
	case xdr.ContractCostTypeBn254FrFromU256:
		return "BN254 scalar from uint256"
	case xdr.ContractCostTypeBn254FrToU256:
		return "BN254 scalar to uint256"
	case xdr.ContractCostTypeBn254FrAddSub:
		return "BN254 scalar add/subtract"
	case xdr.ContractCostTypeBn254FrMul:
		return "BN254 scalar multiply"
	case xdr.ContractCostTypeBn254FrPow:
		return "BN254 scalar exponentiation"
	case xdr.ContractCostTypeBn254FrInv:
		return "BN254 scalar inversion"
	case xdr.ContractCostTypeBn254G1Msm:
		return "BN254 G1 multi-scalar multiplication"
	default:
		return fmt.Sprintf("unknown(%d)", int32(id))
	}
}

// enrichEncodedLedgerKey decodes the opaque EncodedLedgerKey bytes as a
// LedgerKey and produces a concise one-line summary. The raw hex is kept as
// the machine value; the decoded summary becomes the note. Anything that does
// not decode cleanly declines, falling back to the generic hex rendering.
func enrichEncodedLedgerKey(rv reflect.Value) (string, any, bool) {
	ek, valid := rv.Interface().(xdr.EncodedLedgerKey)
	if !valid || len(ek) == 0 {
		return "", nil, false
	}
	var key xdr.LedgerKey
	if err := xdr.SafeUnmarshal(ek, &key); err != nil {
		return "", nil, false
	}
	summary, ok := ledgerKeySummary(key)
	if !ok {
		return "", nil, false
	}
	return summary, hex.EncodeToString(ek), true
}

// ledgerKeySummary renders a LedgerKey as a single human-readable line.
// It covers all current LedgerEntryType arms. For keys that contain
// addresses or hashes, the identifying value is included.
func ledgerKeySummary(key xdr.LedgerKey) (string, bool) {
	switch key.Type {
	case xdr.LedgerEntryTypeAccount:
		if key.Account == nil {
			return "", false
		}
		addr, err := key.Account.AccountId.GetAddress()
		if err != nil {
			return "", false
		}
		return "account key: " + addr, true

	case xdr.LedgerEntryTypeTrustline:
		if key.TrustLine == nil {
			return "", false
		}
		addr, err := key.TrustLine.AccountId.GetAddress()
		if err != nil {
			return "", false
		}
		assetStr := key.TrustLine.Asset.ToAsset().StringCanonical()
		return "trustline key: " + addr + " for " + assetStr, true

	case xdr.LedgerEntryTypeOffer:
		if key.Offer == nil {
			return "", false
		}
		addr, err := key.Offer.SellerId.GetAddress()
		if err != nil {
			return "", false
		}
		return fmt.Sprintf("offer key: #%d by %s", key.Offer.OfferId, addr), true

	case xdr.LedgerEntryTypeData:
		if key.Data == nil {
			return "", false
		}
		addr, err := key.Data.AccountId.GetAddress()
		if err != nil {
			return "", false
		}
		// DataName is a string; use %q to show special characters safely.
		return fmt.Sprintf("data entry key: %q for %s", key.Data.DataName, addr), true

	case xdr.LedgerEntryTypeClaimableBalance:
		if key.ClaimableBalance == nil {
			return "", false
		}
		// BalanceId is a union; v0 carries a Hash.
		var h xdr.Hash
		if key.ClaimableBalance.BalanceId.Type == xdr.ClaimableBalanceIdTypeClaimableBalanceIdTypeV0 &&
			key.ClaimableBalance.BalanceId.V0 != nil {
			h = *key.ClaimableBalance.BalanceId.V0
		} else {
			return "", false
		}
		return "claimable balance key: " + hex.EncodeToString(h[:]), true

	case xdr.LedgerEntryTypeLiquidityPool:
		if key.LiquidityPool == nil {
			return "", false
		}
		// PoolId is a Hash; render as hex prefix (full 64 chars is verbose).
		pid := hex.EncodeToString(key.LiquidityPool.LiquidityPoolId[:])
		return "liquidity pool key: " + pid[:16] + "…", true

	case xdr.LedgerEntryTypeContractData:
		if key.ContractData == nil {
			return "", false
		}
		contractStr, ok := ScAddressString(key.ContractData.Contract)
		if !ok {
			return "", false
		}
		// The ScVal key is the distinguishing part of a contract data key.
		// Render a compact form: kind + short key representation.
		keyStr := scvalShortKey(key.ContractData.Key)
		return "contract data key: " + contractStr + " " + keyStr, true

	case xdr.LedgerEntryTypeContractCode:
		if key.ContractCode == nil {
			return "", false
		}
		hash := hex.EncodeToString(key.ContractCode.Hash[:])
		return "contract code key: " + hash[:16] + "…", true

	case xdr.LedgerEntryTypeConfigSetting:
		if key.ConfigSetting == nil {
			return "", false
		}
		id := key.ConfigSetting.ConfigSettingId
		return "config setting key: " + configSettingShortName(id), true

	case xdr.LedgerEntryTypeTtl:
		if key.Ttl == nil {
			return "", false
		}
		kh := hex.EncodeToString(key.Ttl.KeyHash[:])
		return "ttl key: " + kh[:16] + "…", true

	default:
		return "", false
	}
}

// scvalShortKey produces a compact one-line representation of a contract
// data key ScVal. It handles the common cases: ledger-key-contract-instance,
// symbol, string, bytes, and address. Other types fall back to the SDK's
// String() which is already concise for primitives.
func scvalShortKey(v xdr.ScVal) string {
	switch v.Type {
	case xdr.ScValTypeScvLedgerKeyContractInstance:
		return "(instance)"
	case xdr.ScValTypeScvSymbol:
		return "symbol:" + string(*v.Sym)
	case xdr.ScValTypeScvString:
		// Contract data keys are often symbols; strings may contain arbitrary
		// bytes. Quote and truncate if long.
		s := string(*v.Str)
		if len(s) > 20 {
			s = s[:20] + "…"
		}
		return "string:" + strconv.Quote(s)
	case xdr.ScValTypeScvBytes:
		b := *v.Bytes
		if len(b) > 12 {
			return "bytes:" + hex.EncodeToString(b[:12]) + "…"
		}
		return "bytes:" + hex.EncodeToString(b)
	case xdr.ScValTypeScvAddress:
		if v.Address != nil {
			if addr, ok := ScAddressString(*v.Address); ok {
				return "address:" + addr
			}
		}
		return "address:<invalid>"
	default:
		// For U32, I32, U64, I64, U128, I128, etc., the SDK String() is fine.
		return v.String()
	}
}

// configSettingShortName maps a ConfigSettingId to a concise human name.
// The generated String() includes the full "ConfigSettingIdConfigSetting..."
// prefix; this map strips that noise.
func configSettingShortName(id xdr.ConfigSettingId) string {
	switch id {
	case xdr.ConfigSettingIdConfigSettingContractMaxSizeBytes:
		return "contract max size bytes"
	case xdr.ConfigSettingIdConfigSettingContractComputeV0:
		return "contract compute V0"
	case xdr.ConfigSettingIdConfigSettingContractLedgerCostV0:
		return "contract ledger cost V0"
	case xdr.ConfigSettingIdConfigSettingContractHistoricalDataV0:
		return "contract historical data V0"
	case xdr.ConfigSettingIdConfigSettingContractEventsV0:
		return "contract events V0"
	case xdr.ConfigSettingIdConfigSettingContractBandwidthV0:
		return "contract bandwidth V0"
	case xdr.ConfigSettingIdConfigSettingContractCostParamsCpuInstructions:
		return "contract cost params CPU instructions"
	case xdr.ConfigSettingIdConfigSettingContractCostParamsMemoryBytes:
		return "contract cost params memory bytes"
	case xdr.ConfigSettingIdConfigSettingContractDataKeySizeBytes:
		return "contract data key size bytes"
	case xdr.ConfigSettingIdConfigSettingContractDataEntrySizeBytes:
		return "contract data entry size bytes"
	case xdr.ConfigSettingIdConfigSettingStateArchival:
		return "state archival"
	case xdr.ConfigSettingIdConfigSettingContractExecutionLanes:
		return "contract execution lanes"
	case xdr.ConfigSettingIdConfigSettingLiveSorobanStateSizeWindow:
		return "live soroban state size window"
	case xdr.ConfigSettingIdConfigSettingEvictionIterator:
		return "eviction iterator"
	case xdr.ConfigSettingIdConfigSettingContractParallelComputeV0:
		return "contract parallel compute V0"
	case xdr.ConfigSettingIdConfigSettingContractLedgerCostExtV0:
		return "contract ledger cost ext V0"
	case xdr.ConfigSettingIdConfigSettingScpTiming:
		return "SCP timing"
	case xdr.ConfigSettingIdConfigSettingFrozenLedgerKeys:
		return "frozen ledger keys"
	case xdr.ConfigSettingIdConfigSettingFrozenLedgerKeysDelta:
		return "frozen ledger keys delta"
	case xdr.ConfigSettingIdConfigSettingFreezeBypassTxs:
		return "freeze bypass txs"
	case xdr.ConfigSettingIdConfigSettingFreezeBypassTxsDelta:
		return "freeze bypass txs delta"
	default:
		return fmt.Sprintf("unknown(%d)", id)
	}
}

// enrichConfigSettingId renders a ConfigSettingId enum as its constant name
// plus a short human-friendly label, e.g.
// "ConfigSettingIdConfigSettingContractMaxSizeBytes (contract max size bytes)".
func enrichConfigSettingId(rv reflect.Value) (string, any, bool) {
	id, ok := rv.Interface().(xdr.ConfigSettingId)
	if !ok {
		return "", nil, false
	}
	return "", fmt.Sprintf("%s (%s)", id.String(), configSettingShortName(id)), true
}

// ledgerCountNoteWithOptions renders a ledger-count field (Uint32) as an
// approximate wall-clock duration using opts.effectiveLedgerCloseInterval().
// Multiplication is performed in float64 to avoid uint32/int64 overflow for
// large TTLs such as math.MaxUint32.
func ledgerCountNoteWithOptions(rv reflect.Value, opts EnrichOptions) (string, bool) {
	v, ok := rv.Interface().(xdr.Uint32)
	if !ok {
		return "", false
	}
	interval := opts.effectiveLedgerCloseInterval()
	totalSeconds := float64(v) * interval.Seconds()

	var human string
	if totalSeconds >= 24*3600 {
		days := totalSeconds / (24 * 3600)
		human = fmt.Sprintf("≈%.1f days", days)
	} else {
		d := time.Duration(math.Round(totalSeconds * float64(time.Second)))
		human = "≈" + d.String()
	}
	return human + " (at " + interval.String() + " per ledger)", true
}
