package lens

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/stellar/go-stellar-sdk/xdr"
)

var (
	// ErrInvalidWASMMagic is returned when the binary does not start with \0asm.
	errInvalidWASMMagic = errors.New("invalid WebAssembly magic header")
	// ErrUnsupportedWASMVersion is returned when the WASM version is not 1.
	errUnsupportedWASMVersion = errors.New("unsupported WebAssembly version")
	// ErrNoWASMFound is returned when no WebAssembly bytecode could be extracted from XDR.
	errNoWASMFound = errors.New("no WebAssembly bytecode payload found in XDR")
)

const (
	maxWASMSections       = 1024
	maxWASMFunctions      = 100000
	maxWASMTypes          = 100000
	maxWASMImports        = 100000
	maxWASMExports        = 100000
	maxWASMLocals         = 100000
	maxWASMParams         = 4096
	maxWASMResults        = 4096
	maxWASMInstructions   = 500000
	maxWASMBlockNesting   = 1024
	maxWASMNameLen        = 4096
	maxWASMCustomDataSize = 2 * 1024 * 1024
)

// WASM magic bytes: "\0asm"
var wasmMagic = []byte{0x00, 0x61, 0x73, 0x6D}

// WASMValType represents WebAssembly value types.
type wASMValType byte

const (
	valTypeI32       wASMValType = 0x7F
	valTypeI64       wASMValType = 0x7E
	valTypeF32       wASMValType = 0x7D
	valTypeF64       wASMValType = 0x7C
	valTypeV128      wASMValType = 0x7B
	valTypeFuncRef   wASMValType = 0x70
	valTypeExternRef wASMValType = 0x6F
)

func validWASMValType(v wASMValType) bool {
	switch v {
	case valTypeI32, valTypeI64, valTypeF32, valTypeF64, valTypeV128, valTypeFuncRef, valTypeExternRef:
		return true
	default:
		return false
	}
}

func (v wASMValType) String() string {
	switch v {
	case valTypeI32:
		return "i32"
	case valTypeI64:
		return "i64"
	case valTypeF32:
		return "f32"
	case valTypeF64:
		return "f64"
	case valTypeV128:
		return "v128"
	case valTypeFuncRef:
		return "funcref"
	case valTypeExternRef:
		return "externref"
	default:
		return fmt.Sprintf("0x%02x", byte(v))
	}
}

// WASMFunctionType represents a WebAssembly function signature.
type wASMFunctionType struct {
	Params  []wASMValType
	Results []wASMValType
}

// Signature formats the function signature as (param1, param2) -> (result1).
func (ft wASMFunctionType) Signature() string {
	var sb strings.Builder
	sb.WriteString("(")
	for i, p := range ft.Params {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(p.String())
	}
	sb.WriteString(") -> (")
	for i, r := range ft.Results {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(r.String())
	}
	sb.WriteString(")")
	return sb.String()
}

// WASMExportKind represents kind of export.
type wASMExportKind byte

const (
	ExportKindFunction wASMExportKind = 0x00
	exportKindTable    wASMExportKind = 0x01
	exportKindMemory   wASMExportKind = 0x02
	exportKindGlobal   wASMExportKind = 0x03
)

func (k wASMExportKind) String() string {
	switch k {
	case ExportKindFunction:
		return "function"
	case exportKindTable:
		return "table"
	case exportKindMemory:
		return "memory"
	case exportKindGlobal:
		return "global"
	default:
		return fmt.Sprintf("unknown(%d)", k)
	}
}

// WASMExport represents an export in the WASM module.
type WASMExport struct {
	Name      string
	Kind      wASMExportKind
	Index     uint32
	Signature string
	Type      *wASMFunctionType
}

// WASMImport represents an imported declaration.
type WASMImport struct {
	Module    string
	Field     string
	Kind      wASMExportKind
	TypeIndex uint32
	Signature string
	// HostFunction names the Soroban host function this import resolves to.
	// It is nil for imports that are not in the documented host table.
	HostFunction *SorobanHostFunction
}

// SorobanHostFunction is the documented identity of a host function import.
type SorobanHostFunction struct {
	Name     string
	Category string
	Doc      string
}

// LookupSorobanHostFunction resolves an import's module and field to its
// documented host function. Unknown pairs report false and keep their raw name.
func LookupSorobanHostFunction(module, field string) (SorobanHostFunction, bool) {
	hf, ok := sorobanHostFunctions[[2]string{module, field}]
	return hf, ok
}

// WASMCustomSection represents a custom section (e.g. contractspecv0).
type wASMCustomSection struct {
	Name string
	Data []byte
}

// WASMInstruction represents a disassembled bytecode instruction.
type wASMInstruction struct {
	Offset   int
	Opcode   byte
	Mnemonic string
	Operand  string
}

// WASMFunctionBody represents the disassembled body of a function.
type wASMFunctionBody struct {
	Index        uint32
	Name         string
	Locals       []wASMValType
	Instructions []wASMInstruction
}

// WASMModule represents a parsed WebAssembly binary module.
type wASMModule struct {
	Version            uint32
	Types              []wASMFunctionType
	Imports            []WASMImport
	ImportedFuncCount  int
	Functions          []uint32 // type index for each defined function
	Exports            []WASMExport
	CustomSections     []wASMCustomSection
	FunctionBodies     []wASMFunctionBody
	ExportedSignatures map[string]string
}

// ParseWASM parses a raw WebAssembly bytecode binary.
func ParseWASM(data []byte) (*wASMModule, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("%w: input too short (%d bytes)", errInvalidWASMMagic, len(data))
	}

	if !bytes.Equal(data[:4], wasmMagic) {
		return nil, fmt.Errorf("%w: got %x, expected %x", errInvalidWASMMagic, data[:4], wasmMagic)
	}

	version := binary.LittleEndian.Uint32(data[4:8])
	if version != 1 {
		return nil, fmt.Errorf("%w: version %d", errUnsupportedWASMVersion, version)
	}

	mod := &wASMModule{
		Version:            version,
		ExportedSignatures: make(map[string]string),
	}

	reader := bytes.NewReader(data[8:])
	sectionCount := 0
	seenSections := make(map[byte]bool)

	for reader.Len() > 0 {
		secID, err := reader.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("%w: reading section id: %w", ErrMalformedWASM, err)
		}

		if secID != 0 {
			if seenSections[secID] {
				return nil, fmt.Errorf("%w: duplicate section %d", ErrMalformedWASM, secID)
			}
			seenSections[secID] = true
		}

		secSize, err := readU32Leb128(reader)
		if err != nil {
			return nil, fmt.Errorf("%w: reading section %d size: %w", ErrMalformedWASM, secID, err)
		}
		sectionCount++
		if sectionCount > maxWASMSections {
			return nil, fmt.Errorf("%w: section count exceeds limit (%d)", ErrWASMTooComplex, maxWASMSections)
		}
		if uint64(secSize) > uint64(reader.Len()) {
			return nil, fmt.Errorf("%w: reading section %d payload: declared %d bytes, only %d available",
				ErrMalformedWASM, secID, secSize, reader.Len())
		}

		secData := make([]byte, secSize)
		if _, err := io.ReadFull(reader, secData); err != nil {
			return nil, fmt.Errorf("%w: reading section %d payload: %w", ErrMalformedWASM, secID, err)
		}

		if err := parseSection(mod, secID, secData); err != nil {
			return nil, err
		}
	}

	// Link exports with signatures
	for i := range mod.Exports {
		exp := &mod.Exports[i]
		if exp.Kind == ExportKindFunction {
			sig, ft := resolveFunctionSignature(mod, exp.Index)
			exp.Signature = sig
			exp.Type = ft
			mod.ExportedSignatures[exp.Name] = sig
		}
	}

	return mod, nil
}

func parseSection(mod *wASMModule, secID byte, data []byte) error {
	r := bytes.NewReader(data)

	switch secID {
	case 0: // Custom Section
		name, err := readName(r)
		if err != nil {
			return fmt.Errorf("%w: custom section name: %w", ErrMalformedWASM, err)
		}
		if r.Len() > maxWASMCustomDataSize {
			return fmt.Errorf("%w: custom section %q exceeds size limit (%d bytes)", ErrWASMTooComplex, name, maxWASMCustomDataSize)
		}
		rem := make([]byte, r.Len())
		if _, err := io.ReadFull(r, rem); err != nil {
			return fmt.Errorf("%w: reading custom section payload: %w", ErrMalformedWASM, err)
		}
		mod.CustomSections = append(mod.CustomSections, wASMCustomSection{
			Name: name,
			Data: rem,
		})

	case 1: // Type Section
		count, err := readU32Leb128(r)
		if err != nil {
			return fmt.Errorf("%w: type section count: %w", ErrMalformedWASM, err)
		}
		if count > maxWASMTypes {
			return fmt.Errorf("%w: type count %d exceeds limit (%d)", ErrWASMTooComplex, count, maxWASMTypes)
		}
		if uint64(count) > uint64(r.Len()) {
			return fmt.Errorf("%w: type section count %d exceeds remaining %d bytes", ErrMalformedWASM, count, r.Len())
		}
		for i := uint32(0); i < count; i++ {
			form, err := r.ReadByte()
			if err != nil {
				return fmt.Errorf("%w: type %d missing form: %w", ErrMalformedWASM, i, err)
			}
			if form != 0x60 {
				return fmt.Errorf("%w: type %d invalid form 0x%02x", ErrMalformedWASM, i, form)
			}
			paramCount, err := readU32Leb128(r)
			if err != nil {
				return fmt.Errorf("%w: type %d param count: %w", ErrMalformedWASM, i, err)
			}
			if paramCount > maxWASMParams {
				return fmt.Errorf("%w: type %d param count %d exceeds limit (%d)", ErrWASMTooComplex, i, paramCount, maxWASMParams)
			}
			if uint64(paramCount) > uint64(r.Len()) {
				return fmt.Errorf("%w: type %d param count %d exceeds remaining %d bytes",
					ErrMalformedWASM, i, paramCount, r.Len())
			}
			params := make([]wASMValType, paramCount)
			for p := uint32(0); p < paramCount; p++ {
				b, err := r.ReadByte()
				if err != nil {
					return fmt.Errorf("%w: type %d param %d: %w", ErrMalformedWASM, i, p, err)
				}
				vt := wASMValType(b)
				if !validWASMValType(vt) {
					return fmt.Errorf("%w: type %d invalid param value type 0x%02x", ErrMalformedWASM, i, b)
				}
				params[p] = vt
			}
			resCount, err := readU32Leb128(r)
			if err != nil {
				return fmt.Errorf("%w: type %d result count: %w", ErrMalformedWASM, i, err)
			}
			if resCount > maxWASMResults {
				return fmt.Errorf("%w: type %d result count %d exceeds limit (%d)", ErrWASMTooComplex, i, resCount, maxWASMResults)
			}
			if uint64(resCount) > uint64(r.Len()) {
				return fmt.Errorf("%w: type %d result count %d exceeds remaining %d bytes",
					ErrMalformedWASM, i, resCount, r.Len())
			}
			results := make([]wASMValType, resCount)
			for p := uint32(0); p < resCount; p++ {
				b, err := r.ReadByte()
				if err != nil {
					return fmt.Errorf("%w: type %d result %d: %w", ErrMalformedWASM, i, p, err)
				}
				vt := wASMValType(b)
				if !validWASMValType(vt) {
					return fmt.Errorf("%w: type %d invalid result value type 0x%02x", ErrMalformedWASM, i, b)
				}
				results[p] = vt
			}
			mod.Types = append(mod.Types, wASMFunctionType{
				Params:  params,
				Results: results,
			})
		}

	case 2: // Import Section
		count, err := readU32Leb128(r)
		if err != nil {
			return fmt.Errorf("%w: import section count: %w", ErrMalformedWASM, err)
		}
		if count > maxWASMImports {
			return fmt.Errorf("%w: import count %d exceeds limit (%d)", ErrWASMTooComplex, count, maxWASMImports)
		}
		for i := uint32(0); i < count; i++ {
			moduleName, err := readName(r)
			if err != nil {
				return err
			}
			fieldName, err := readName(r)
			if err != nil {
				return err
			}
			kind, err := r.ReadByte()
			if err != nil {
				return err
			}
			imp := WASMImport{
				Module: moduleName,
				Field:  fieldName,
				Kind:   wASMExportKind(kind),
			}
			switch wASMExportKind(kind) {
			case ExportKindFunction:
				typeIdx, err := readU32Leb128(r)
				if err != nil {
					return err
				}
				imp.TypeIndex = typeIdx
				mod.ImportedFuncCount++
				if mod.ImportedFuncCount > maxWASMFunctions {
					return fmt.Errorf("%w: imported function count exceeds limit (%d)", ErrWASMTooComplex, maxWASMFunctions)
				}
				if uint64(typeIdx) < uint64(len(mod.Types)) {
					imp.Signature = mod.Types[typeIdx].Signature()
				}
			case exportKindTable:
				if _, err := r.ReadByte(); err != nil {
					return fmt.Errorf("%w: table element type: %w", ErrMalformedWASM, err)
				}
				if err := skipLimits(r); err != nil {
					return fmt.Errorf("%w: table limits: %w", ErrMalformedWASM, err)
				}
			case exportKindMemory:
				if err := skipLimits(r); err != nil {
					return fmt.Errorf("%w: memory limits: %w", ErrMalformedWASM, err)
				}
			case exportKindGlobal:
				if _, err := r.ReadByte(); err != nil {
					return fmt.Errorf("%w: global content type: %w", ErrMalformedWASM, err)
				}
				if _, err := r.ReadByte(); err != nil {
					return fmt.Errorf("%w: global mutability: %w", ErrMalformedWASM, err)
				}
			}
			if imp.Kind == ExportKindFunction {
				if hf, ok := LookupSorobanHostFunction(imp.Module, imp.Field); ok {
					imp.HostFunction = &hf
				}
			}
			mod.Imports = append(mod.Imports, imp)
		}

	case 3: // Function Section
		count, err := readU32Leb128(r)
		if err != nil {
			return fmt.Errorf("%w: function section count: %w", ErrMalformedWASM, err)
		}
		if count > maxWASMFunctions-uint32(mod.ImportedFuncCount) {
			return fmt.Errorf("%w: function count %d exceeds limit (%d total)", ErrWASMTooComplex, count, maxWASMFunctions)
		}
		for i := uint32(0); i < count; i++ {
			typeIdx, err := readU32Leb128(r)
			if err != nil {
				return err
			}
			mod.Functions = append(mod.Functions, typeIdx)
		}

	case 7: // Export Section
		count, err := readU32Leb128(r)
		if err != nil {
			return fmt.Errorf("%w: export section count: %w", ErrMalformedWASM, err)
		}
		if count > maxWASMExports {
			return fmt.Errorf("%w: export count %d exceeds limit (%d)", ErrWASMTooComplex, count, maxWASMExports)
		}
		for i := uint32(0); i < count; i++ {
			name, err := readName(r)
			if err != nil {
				return err
			}
			kind, err := r.ReadByte()
			if err != nil {
				return err
			}
			idx, err := readU32Leb128(r)
			if err != nil {
				return err
			}
			mod.Exports = append(mod.Exports, WASMExport{
				Name:  name,
				Kind:  wASMExportKind(kind),
				Index: idx,
			})
		}

	case 10: // Code Section
		count, err := readU32Leb128(r)
		if err != nil {
			return fmt.Errorf("%w: code section count: %w", ErrMalformedWASM, err)
		}
		if count > maxWASMFunctions-uint32(mod.ImportedFuncCount) {
			return fmt.Errorf("%w: code section function count %d exceeds limit (%d total)", ErrWASMTooComplex, count, maxWASMFunctions)
		}
		for i := uint32(0); i < count; i++ {
			bodySize, err := readU32Leb128(r)
			if err != nil {
				return fmt.Errorf("%w: code section body %d size: %w", ErrMalformedWASM, i, err)
			}
			if uint64(bodySize) > uint64(r.Len()) {
				return fmt.Errorf("%w: code section body %d declares %d bytes, only %d available",
					ErrMalformedWASM, i, bodySize, r.Len())
			}
			bodyBytes := make([]byte, bodySize)
			if _, err := io.ReadFull(r, bodyBytes); err != nil {
				return fmt.Errorf("%w: code section body %d: %w", ErrMalformedWASM, i, err)
			}
			body, err := disassembleFunctionBody(uint32(mod.ImportedFuncCount)+i, bodyBytes)
			if errors.Is(err, ErrWASMTooComplex) {
				return err
			}
			if err != nil {
				return fmt.Errorf("%w: code section body %d: %w", ErrMalformedWASM, i, err)
			}
			mod.FunctionBodies = append(mod.FunctionBodies, body)
		}

	default:
		return fmt.Errorf("%w: unknown section id %d", ErrMalformedWASM, secID)
	}

	return nil
}

func skipLimits(r *bytes.Reader) error {
	flags, err := r.ReadByte()
	if err != nil {
		return err
	}
	_, err = readU32Leb128(r)
	if err != nil {
		return err
	}
	if flags == 1 {
		_, err = readU32Leb128(r)
		if err != nil {
			return err
		}
	}
	return nil
}

func readName(r *bytes.Reader) (string, error) {
	lenU32, err := readU32Leb128(r)
	if err != nil {
		return "", err
	}
	if lenU32 > maxWASMNameLen {
		return "", fmt.Errorf("%w: name length %d exceeds limit (%d)", ErrWASMTooComplex, lenU32, maxWASMNameLen)
	}
	if uint64(lenU32) > uint64(r.Len()) {
		return "", fmt.Errorf("%w: name length %d exceeds remaining %d bytes", ErrMalformedWASM, lenU32, r.Len())
	}
	buf := make([]byte, lenU32)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", fmt.Errorf("%w: reading name: %w", ErrMalformedWASM, err)
	}
	return string(buf), nil
}

func readU32Leb128(r io.ByteReader) (uint32, error) {
	var result uint32
	var shift uint
	for i := 0; ; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, fmt.Errorf("%w: reading LEB128 integer: %w", ErrMalformedWASM, err)
		}
		if i == 4 && b&0xF0 != 0 {
			return 0, fmt.Errorf("%w: LEB128 integer overflow (exceeds 5 bytes)", ErrMalformedWASM)
		}
		result |= uint32(b&0x7F) << shift
		if (b & 0x80) == 0 {
			break
		}
		shift += 7
	}
	return result, nil
}

func readI32Leb128(r io.ByteReader) (int32, error) {
	var result int32
	var shift uint
	var b byte
	var err error
	for i := 0; ; i++ {
		b, err = r.ReadByte()
		if err != nil {
			return 0, fmt.Errorf("%w: reading LEB128 integer: %w", ErrMalformedWASM, err)
		}
		if i == 4 && b&0x80 != 0 {
			return 0, fmt.Errorf("%w: LEB128 integer overflow (exceeds 5 bytes)", ErrMalformedWASM)
		}
		result |= int32(b&0x7F) << shift
		shift += 7
		if (b & 0x80) == 0 {
			break
		}
	}
	if shift < 32 && (b&0x40) != 0 {
		result |= -(1 << shift)
	}
	return result, nil
}

func resolveFunctionSignature(mod *wASMModule, funcIdx uint32) (string, *wASMFunctionType) {
	if uint64(funcIdx) < uint64(mod.ImportedFuncCount) {
		for _, imp := range mod.Imports {
			if imp.Kind == ExportKindFunction {
				if funcIdx == 0 {
					if uint64(imp.TypeIndex) < uint64(len(mod.Types)) {
						ft := &mod.Types[imp.TypeIndex]
						return ft.Signature(), ft
					}
					return imp.Signature, nil
				}
				funcIdx--
			}
		}
	}

	definedIdx := int64(funcIdx) - int64(mod.ImportedFuncCount)
	if definedIdx >= 0 && uint64(definedIdx) < uint64(len(mod.Functions)) {
		typeIdx := mod.Functions[definedIdx]
		if uint64(typeIdx) < uint64(len(mod.Types)) {
			ft := &mod.Types[typeIdx]
			return ft.Signature(), ft
		}
	}

	return "() -> ()", nil
}

func disassembleFunctionBody(funcIdx uint32, bodyBytes []byte) (wASMFunctionBody, error) {
	r := bytes.NewReader(bodyBytes)
	body := wASMFunctionBody{
		Index: funcIdx,
	}

	localCount, err := readU32Leb128(r)
	if err != nil {
		return body, err
	}
	if localCount > maxWASMLocals {
		return body, fmt.Errorf("%w: local decl count %d exceeds limit (%d)", ErrWASMTooComplex, localCount, maxWASMLocals)
	}

	totalLocals := 0
	for i := uint32(0); i < localCount; i++ {
		count, err := readU32Leb128(r)
		if err != nil {
			return body, err
		}
		vtByte, err := r.ReadByte()
		if err != nil {
			return body, err
		}
		totalLocals += int(count)
		if totalLocals > maxWASMLocals {
			return body, fmt.Errorf("%w: local count %d exceeds limit (%d)", ErrWASMTooComplex, totalLocals, maxWASMLocals)
		}
		for c := uint32(0); c < count; c++ {
			body.Locals = append(body.Locals, wASMValType(vtByte))
		}
	}

	offset := len(bodyBytes) - r.Len()
	blockDepth := 0
	for r.Len() > 0 {
		if len(body.Instructions) >= maxWASMInstructions {
			return body, fmt.Errorf("%w: instruction count exceeds limit (%d)", ErrWASMTooComplex, maxWASMInstructions)
		}
		currOffset := offset + (len(bodyBytes) - r.Len())
		op, err := r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return body, err
		}

		inst := wASMInstruction{
			Offset:   currOffset,
			Opcode:   op,
			Mnemonic: opcodeMnemonic(op),
		}

		// Read immediate operands for common opcodes
		switch op {
		case 0x02, 0x03, 0x04: // block, loop, if (blocktype)
			blockDepth++
			if blockDepth > maxWASMBlockNesting {
				return body, fmt.Errorf("%w: block nesting depth %d exceeds limit (%d)", ErrWASMTooComplex, blockDepth, maxWASMBlockNesting)
			}
			bt, err := r.ReadByte()
			if err != nil {
				return body, err
			}
			inst.Operand = fmt.Sprintf("blocktype:0x%02x", bt)
		case 0x0B: // end
			if blockDepth > 0 {
				blockDepth--
			}
		case 0x0C, 0x0D: // br, br_if
			target, err := readU32Leb128(r)
			if err != nil {
				return body, err
			}
			inst.Operand = fmt.Sprintf("label:%d", target)
		case 0x10: // call
			target, err := readU32Leb128(r)
			if err != nil {
				return body, err
			}
			inst.Operand = fmt.Sprintf("func:%d", target)
		case 0x20, 0x21, 0x22: // local.get, local.set, local.tee
			target, err := readU32Leb128(r)
			if err != nil {
				return body, err
			}
			inst.Operand = fmt.Sprintf("local:%d", target)
		case 0x23, 0x24: // global.get, global.set
			target, err := readU32Leb128(r)
			if err != nil {
				return body, err
			}
			inst.Operand = fmt.Sprintf("global:%d", target)
		case 0x41: // i32.const
			val, err := readI32Leb128(r)
			if err != nil {
				return body, err
			}
			inst.Operand = fmt.Sprintf("%d", val)
		}

		body.Instructions = append(body.Instructions, inst)
		if op == 0x0B && r.Len() == 0 { // end of function
			break
		}
	}

	return body, nil
}

func opcodeMnemonic(op byte) string {
	switch op {
	case 0x00:
		return "unreachable"
	case 0x01:
		return "nop"
	case 0x02:
		return "block"
	case 0x03:
		return "loop"
	case 0x04:
		return "if"
	case 0x05:
		return "else"
	case 0x0B:
		return "end"
	case 0x0C:
		return "br"
	case 0x0D:
		return "br_if"
	case 0x0F:
		return "return"
	case 0x10:
		return "call"
	case 0x1A:
		return "drop"
	case 0x1B:
		return "select"
	case 0x20:
		return "local.get"
	case 0x21:
		return "local.set"
	case 0x22:
		return "local.tee"
	case 0x23:
		return "global.get"
	case 0x24:
		return "global.set"
	case 0x41:
		return "i32.const"
	case 0x42:
		return "i64.const"
	case 0x45:
		return "i32.eqz"
	case 0x46:
		return "i32.eq"
	case 0x47:
		return "i32.ne"
	case 0x6A:
		return "i32.add"
	case 0x6B:
		return "i32.sub"
	case 0x6C:
		return "i32.mul"
	case 0x7C:
		return "i64.add"
	case 0x7D:
		return "i64.sub"
	default:
		return fmt.Sprintf("0x%02x", op)
	}
}

// Inspect formats a human-readable summary of the WASM module.
func (mod *wASMModule) Inspect() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "WebAssembly Module (version %d)\n", mod.Version)
	sb.WriteString("===============================\n")
	fmt.Fprintf(&sb, "Types: %d, Imports: %d, Functions: %d, Exports: %d\n\n",
		len(mod.Types), len(mod.Imports), len(mod.Functions), len(mod.Exports))

	if len(mod.Exports) > 0 {
		sb.WriteString("Exported Functions & Signatures:\n")
		for _, exp := range mod.Exports {
			if exp.Kind == ExportKindFunction {
				fmt.Fprintf(&sb, "  • %-20s %s (index %d)\n", exp.Name, exp.Signature, exp.Index)
			} else {
				fmt.Fprintf(&sb, "  • %-20s [%s %d]\n", exp.Name, exp.Kind, exp.Index)
			}
		}
		sb.WriteString("\n")
	}

	if len(mod.Imports) > 0 {
		sb.WriteString("Imports:\n")
		byCategory := map[string][]string{}
		var categories []string
		for _, imp := range mod.Imports {
			cat := "other"
			line := fmt.Sprintf("  • %s::%s [%s %s]", imp.Module, imp.Field, imp.Kind, imp.Signature)
			if imp.HostFunction != nil {
				cat = imp.HostFunction.Category
				line = fmt.Sprintf("  • %s::%s %s [%s %s]", imp.Module, imp.Field, imp.HostFunction.Name, imp.Kind, imp.Signature)
			}
			if _, seen := byCategory[cat]; !seen {
				categories = append(categories, cat)
			}
			byCategory[cat] = append(byCategory[cat], line)
		}
		sort.SliceStable(categories, func(i, j int) bool {
			if (categories[i] == "other") != (categories[j] == "other") {
				return categories[j] == "other"
			}
			return categories[i] < categories[j]
		})
		for _, cat := range categories {
			fmt.Fprintf(&sb, " %s:\n", cat)
			for _, line := range byCategory[cat] {
				sb.WriteString(line + "\n")
			}
		}
		sb.WriteString("\n")
	}

	if len(mod.CustomSections) > 0 {
		sb.WriteString("Custom Sections:\n")
		for _, cs := range mod.CustomSections {
			fmt.Fprintf(&sb, "  • %-20s (%d bytes)\n", cs.Name, len(cs.Data))
		}
		sb.WriteString("\n")
	}

	return sb.String()
}

// ExtractWASMFromXDR attempts to locate and extract embedded WASM bytecode from
// a decoded XDR Value or raw struct.
func ExtractWASMFromXDR(v *Value) ([]byte, error) {
	if v == nil || (v.Raw == nil && v.Node == nil) {
		return nil, errNoWASMFound
	}

	// 1. Check if Value is ContractCodeEntry
	if entry, ok := v.Raw.(*xdr.ContractCodeEntry); ok {
		if len(entry.Code) >= 4 && bytes.Equal(entry.Code[:4], wasmMagic) {
			return entry.Code, nil
		}
	}

	// 2. Check if Value is TransactionEnvelope
	if env, ok := v.Raw.(*xdr.TransactionEnvelope); ok {
		var ops []xdr.Operation
		switch env.Type {
		case xdr.EnvelopeTypeEnvelopeTypeTxV0:
			ops = env.V0.Tx.Operations
		case xdr.EnvelopeTypeEnvelopeTypeTx:
			ops = env.V1.Tx.Operations
		case xdr.EnvelopeTypeEnvelopeTypeTxFeeBump:
			ops = env.FeeBump.Tx.InnerTx.V1.Tx.Operations
		}
		for _, op := range ops {
			if op.Body.Type == xdr.OperationTypeInvokeHostFunction && op.Body.InvokeHostFunctionOp != nil {
				hf := op.Body.InvokeHostFunctionOp.HostFunction
				if hf.Type == xdr.HostFunctionTypeHostFunctionTypeUploadContractWasm && hf.Wasm != nil {
					wasmBytes := *hf.Wasm
					if len(wasmBytes) >= 4 && bytes.Equal(wasmBytes[:4], wasmMagic) {
						return wasmBytes, nil
					}
				}
			}
		}
	}

	// 3. Fallback: recursively search Node for any byte slice starting with wasmMagic
	if v.Node != nil {
		if found := searchWasmInNode(v.Node); len(found) > 0 {
			return found, nil
		}
	}

	return nil, errNoWASMFound
}

func searchWasmInNode(n *Node) []byte {
	if n == nil {
		return nil
	}
	if b, ok := n.Value.([]byte); ok && len(b) >= 4 && bytes.Equal(b[:4], wasmMagic) {
		return b
	}
	for _, c := range n.Children {
		if found := searchWasmInNode(c); len(found) > 0 {
			return found
		}
	}
	return nil
}
