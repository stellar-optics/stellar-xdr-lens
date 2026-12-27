package lens

// ErrorKind identifies a class of errors returned by the lens library.
// Callers can inspect it with errors.As, or use the Err-prefixed sentinels
// with errors.Is when they need to match one specific failure.
type errorKind string

// Error kinds are stable identifiers and their text is also the default
// human-readable message for each sentinel.
const (
	errorKindEmptyInput               errorKind = "empty input"
	errorKindInvalidBase64            errorKind = "input is not valid base64"
	errorKindInvalidXDR               errorKind = "invalid XDR"
	errorKindNoMatch                  errorKind = "input did not decode as any known XDR type"
	errorKindUnknownType              errorKind = "unknown XDR type"
	errorKindInvalidArgument          errorKind = "invalid argument"
	errorKindUnsupportedType          errorKind = "unsupported XDR type"
	errorKindNotAsset                 errorKind = "value is not a classic asset"
	errorKindInvalidNetworkPassphrase errorKind = "network passphrase must not be empty"
	errorKindMalformedAsset           errorKind = "malformed asset"
	errorKindNotWASM                  errorKind = "not a version 1 WASM module"
	errorKindMalformedWASM            errorKind = "malformed WASM module"
	errorKindWASMTooComplex           errorKind = "WASM module exceeds parser limits"
	errorKindNoContractSpecSection    errorKind = "contract WASM does not contain a contractspecv0 section"
	errorKindInvalidWasm              errorKind = "invalid WebAssembly binary header"
	errorKindTypeNotFound             errorKind = "spec type not found"
	errorKindFunctionNotFound         errorKind = "function not found in contract spec"
	errorKindInvalidContractSpec      errorKind = "invalid contract spec"
	errorKindNodeNotFound             errorKind = "path not found in decoded tree"
)

func (kind errorKind) Error() string { return string(kind) }

// ErrEmptyInput is returned when an API receives an empty payload.
var ErrEmptyInput error = errorKindEmptyInput

// ErrInvalidBase64 is returned when an XDR payload is not valid base64.
var ErrInvalidBase64 error = errorKindInvalidBase64

// ErrInvalidXDR is returned when a payload cannot be decoded as XDR.
var ErrInvalidXDR error = errorKindInvalidXDR

// ErrNoMatch is returned when a payload does not decode as any known XDR type.
var ErrNoMatch error = errorKindNoMatch

// ErrUnknownType is returned when a caller names a type that is not registered.
var ErrUnknownType error = errorKindUnknownType

// ErrInvalidArgument is returned when a library function receives an invalid value.
var ErrInvalidArgument error = errorKindInvalidArgument

// ErrUnsupportedType is returned when an operation does not support a decoded XDR type.
var ErrUnsupportedType error = errorKindUnsupportedType

// ErrNotAsset is returned when a value offered for asset inspection is not a classic Asset.
var ErrNotAsset error = errorKindNotAsset

// ErrInvalidNetworkPassphrase is returned when an asset derivation has no network passphrase.
var ErrInvalidNetworkPassphrase error = errorKindInvalidNetworkPassphrase

// ErrMalformedAsset is returned when an asset contains invalid union data.
var ErrMalformedAsset error = errorKindMalformedAsset

// ErrNotWASM is returned when a contract's bytecode is not a version 1 WASM module.
var ErrNotWASM error = errorKindNotWASM

// ErrMalformedWASM is returned when a module's section structure or an embedded metadata stream is corrupt.
var ErrMalformedWASM error = errorKindMalformedWASM

// ErrWASMTooComplex is returned when a WASM module exceeds defensive parser limits.
var ErrWASMTooComplex error = errorKindWASMTooComplex

// ErrNoContractSpecSection is returned when a WASM binary contains no contractspecv0 section.
var ErrNoContractSpecSection error = errorKindNoContractSpecSection

// ErrInvalidWasm is returned when the data does not start with the WASM magic header.
var ErrInvalidWasm error = errorKindInvalidWasm

// ErrTypeNotFound is returned when a spec type name is not defined in the contract spec.
var ErrTypeNotFound error = errorKindTypeNotFound

// ErrFunctionNotFound is returned when a function name is not defined in the contract spec.
var ErrFunctionNotFound error = errorKindFunctionNotFound

// ErrInvalidContractSpec is returned when contract spec data cannot be parsed.
var ErrInvalidContractSpec error = errorKindInvalidContractSpec

// ErrNodeNotFound is returned when a selected path does not exist in the decoded value.
var ErrNodeNotFound error = errorKindNodeNotFound
