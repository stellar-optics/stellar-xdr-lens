package lens

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"reflect"
	"strings"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// AuthFailure explains a Soroban contract authorization failure.
// This covers invalid signatures, expired nonce sequences, and missing
// authorization entries that prevent a transaction from executing.
type AuthFailure struct {
	// FailureKind is the category of authorization failure.
	FailureKind string
	// OperationIndex is the index of the failing operation.
	OperationIndex int
	// MissingAuthenticator describes what authenticator is missing, if known.
	MissingAuthenticator string
	// NonceExpiry explains if and when a nonce expired, if applicable.
	NonceExpiry string
	// Summary plain-English summary of the failure.
	Summary string
	// Hint suggests the next debugging step.
	Hint string
	// ExpiredLedger is the ledger at which the authorization signature expired.
	ExpiredLedger uint32
	// CurrentLedger is the ledger sequence against which expiration was verified.
	CurrentLedger uint32
}

// NewAuthFailure creates a new AuthFailure diagnosis.
func NewAuthFailure(failureKind string, operationIndex int, missingAuthenticator, nonceExpiry, summary, hint string) *AuthFailure {
	return &AuthFailure{
		FailureKind:          failureKind,
		OperationIndex:       operationIndex,
		MissingAuthenticator: missingAuthenticator,
		NonceExpiry:          nonceExpiry,
		Summary:              summary,
		Hint:                 hint,
	}
}

// NewAuthExpirationFailure creates an AuthFailure for an expired signature expiration ledger.
func NewAuthExpirationFailure(operationIndex int, expiredLedger, currentLedger uint32) *AuthFailure {
	return &AuthFailure{
		FailureKind:    "signature_expired",
		OperationIndex: operationIndex,
		NonceExpiry:    fmt.Sprintf("expired at ledger %d (current ledger: %d)", expiredLedger, currentLedger),
		Summary:        fmt.Sprintf("Authorization expired at ledger %d (current ledger: %d)", expiredLedger, currentLedger),
		Hint:           fmt.Sprintf("Authorization expired at ledger %d (current ledger: %d). Refresh signature nonce and expiration before resubmitting.", expiredLedger, currentLedger),
		ExpiredLedger:  expiredLedger,
		CurrentLedger:  currentLedger,
	}
}

// String renders the diagnosis as a single line.
func (a *AuthFailure) String() string {
	if a == nil {
		return "<nil>"
	}
	return a.Summary
}

// DiagnosticReport renders a multi-line report suitable for CLI output.
func (a *AuthFailure) DiagnosticReport() string {
	if a == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Soroban authorization failure:\n")
	fmt.Fprintf(&b, "  Kind:          %s\n", a.FailureKind)
	fmt.Fprintf(&b, "  Operation:     %d\n", a.OperationIndex)
	if a.MissingAuthenticator != "" {
		fmt.Fprintf(&b, "  Missing:       %s\n", a.MissingAuthenticator)
	}
	if a.NonceExpiry != "" {
		fmt.Fprintf(&b, "  Nonce expiry:  %s\n", a.NonceExpiry)
	}
	fmt.Fprintf(&b, "  Summary:       %s\n", a.Summary)
	fmt.Fprintf(&b, "  Hint:          %s\n", a.Hint)
	return b.String()
}

// DiagnoseAuthFailure diagnoses a Soroban authorization failure from an
// operation result. This is a purely local, offline diagnosis - no network
// calls are made.
//
// It identifies three categories of auth failures:
//  1. Missing or invalid signature authorization entries
//  2. Expired or invalid nonce sequences
//  3. Missing contract-level auth entries
func DiagnoseAuthFailure(opResult xdr.OperationResult, operationIndex int) *AuthFailure {
	// Check if the inner result code indicates an auth failure
	if opResult.Code != xdr.OperationResultCodeOpInner {
		return nil
	}

	node := buildNode("", reflect.ValueOf(opResult), 0)
	if node == nil {
		return nil
	}

	tr := node.Child("Tr")
	if tr == nil {
		return nil
	}

	// Look for the invoked contract's auth-related fields
	for _, arm := range tr.Children {
		// Check for auth entry related arms
		if arm.Name == "Auth" || strings.HasPrefix(arm.Name, "Auth") {
			// Extract auth details
			var missingAuth, nonceExpiry, summary, hint string

			// Look for specific auth code children
			if codeNode := arm.Child("Code"); codeNode != nil {
				if code, ok := codeNode.Value.(string); ok {
					switch {
					case strings.Contains(code, "Auth") && strings.Contains(code, "Missing"):
						missingAuth = code
						summary = "Missing or invalid Soroban authorization entry"
						hint = "Collect the missing authorization entry and sign the authorizeEntry payload with the required signers"
					case strings.Contains(code, "Nonce") && strings.Contains(code, "Expired"):
						nonceExpiry = code
						summary = "Soroban nonce sequence has expired"
						hint = "Rebuild the transaction with a fresh nonce sequence or extend the time bounds"
					default:
						summary = "Authorization failure: " + code
					}
				}
			}

			if summary != "" {
				return NewAuthFailure(
					getFailureKind(missingAuth, nonceExpiry),
					operationIndex,
					missingAuth,
					nonceExpiry,
					summary,
					hint,
				)
			}
		}

		// Also check for general result code patterns
		if codeNode := arm.Child("Code"); codeNode != nil {
			if code, ok := codeNode.Value.(string); ok {
				switch {
				case strings.Contains(code, "AuthMissing") || strings.Contains(code, "auth_missing"):
					return NewAuthFailure(
						"auth_missing",
						operationIndex,
						"missing authorization entry",
						"",
						"Missing or invalid Soroban authorization entry",
						"Collect the missing authorization entry and sign the authorizeEntry payload with the required signers",
					)
				case strings.Contains(code, "NonceExpired") || strings.Contains(code, "nonce_expired"):
					return NewAuthFailure(
						"nonce_expired",
						operationIndex,
						"",
						"nonce sequence expired",
						"Soroban nonce sequence has expired",
						"Rebuild the transaction with a fresh nonce sequence or extend the time bounds",
					)
				}
			}
		}
	}

	return nil
}

// getFailureKind determines the kind of auth failure from the code and hint text.
func getFailureKind(missingAuth, nonceExpiry string) string {
	if missingAuth != "" && strings.Contains(missingAuth, "Missing") {
		return "auth_missing"
	}
	if nonceExpiry != "" && strings.Contains(nonceExpiry, "Expired") {
		return "nonce_expired"
	}
	return "auth_failure"
}

// Host function kinds reported by HostFunctionInvocation.
const (
	HostFunctionInvokeContract     = "invoke_contract"
	HostFunctionCreateContract     = "create_contract"
	HostFunctionUploadContractWasm = "upload_contract_wasm"
)

// HostFunctionInvocation is what an InvokeHostFunction operation asked the
// host to do: which host function, against which contract and function, and
// with how many authorization entries attached.
type HostFunctionInvocation struct {
	// Kind is one of HostFunctionInvokeContract, HostFunctionCreateContract
	// or HostFunctionUploadContractWasm.
	Kind string `json:"kind"`
	// ContractID is the C... strkey of the contract being called.
	ContractID string `json:"contractId,omitempty"`
	// FunctionName is the exported contract function being called.
	FunctionName string `json:"functionName,omitempty"`
	// ArgCount is the number of arguments passed to the function.
	ArgCount int `json:"argCount,omitempty"`
	// WasmSize is the size in bytes of uploaded contract code.
	WasmSize int `json:"wasmSize,omitempty"`
	// AuthEntries is the number of Soroban authorization entries attached,
	// and AddressAuthEntries how many of them carry their own signature
	// (address credentials) rather than relying on the source account.
	AuthEntries        int `json:"authEntries,omitempty"`
	AddressAuthEntries int `json:"addressAuthEntries,omitempty"`
}

// DescribeHostFunctionInvocation extracts the invocation context of an
// InvokeHostFunction operation, the part a failure explanation has to name
// for a developer to recognise their call.
func DescribeHostFunctionInvocation(op xdr.InvokeHostFunctionOp) HostFunctionInvocation {
	inv := HostFunctionInvocation{AuthEntries: len(op.Auth)}
	for _, entry := range op.Auth {
		if entry.Credentials.Type != xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
			inv.AddressAuthEntries++
		}
	}
	switch op.HostFunction.Type {
	case xdr.HostFunctionTypeHostFunctionTypeInvokeContract:
		inv.Kind = HostFunctionInvokeContract
		if args, ok := op.HostFunction.GetInvokeContract(); ok {
			if addr, err := args.ContractAddress.String(); err == nil {
				inv.ContractID = addr
			}
			inv.FunctionName = string(args.FunctionName)
			inv.ArgCount = len(args.Args)
		}
	case xdr.HostFunctionTypeHostFunctionTypeCreateContract,
		xdr.HostFunctionTypeHostFunctionTypeCreateContractV2:
		inv.Kind = HostFunctionCreateContract
	case xdr.HostFunctionTypeHostFunctionTypeUploadContractWasm:
		inv.Kind = HostFunctionUploadContractWasm
		if wasm, ok := op.HostFunction.GetWasm(); ok {
			inv.WasmSize = len(wasm)
		}
	}
	return inv
}

// Target names the invocation the way failure messages refer to it:
// "contract C...::transfer", "contract creation" or "contract upload".
func (h HostFunctionInvocation) Target() string {
	switch h.Kind {
	case HostFunctionInvokeContract:
		return fmt.Sprintf("contract %s function %s", h.ContractID, h.FunctionName)
	case HostFunctionCreateContract:
		return "contract creation"
	case HostFunctionUploadContractWasm:
		return fmt.Sprintf("contract upload (%d bytes of WASM)", h.WasmSize)
	}
	return "host function"
}

// Context renders the invocation as one line of detail for a Reason.
func (h HostFunctionInvocation) Context() string {
	var b strings.Builder
	b.WriteString(h.Kind)
	if h.Kind == HostFunctionInvokeContract {
		fmt.Fprintf(&b, ": contract %s, function %s, %d argument(s)", h.ContractID, h.FunctionName, h.ArgCount)
	}
	if h.AuthEntries > 0 {
		fmt.Fprintf(&b, "; %d authorization entr", h.AuthEntries)
		if h.AuthEntries == 1 {
			b.WriteString("y")
		} else {
			b.WriteString("ies")
		}
		if h.AddressAuthEntries > 0 {
			fmt.Fprintf(&b, " (%d with address credentials)", h.AddressAuthEntries)
		}
	}
	return b.String()
}

// getAddressCredentials extracts the SorobanAddressCredentials from any of the address-based credentials arms.
func getAddressCredentials(creds xdr.SorobanCredentials) *xdr.SorobanAddressCredentials {
	switch creds.Type {
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddress:
		return creds.Address
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddressV2:
		return creds.AddressV2
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddressWithDelegates:
		if creds.AddressWithDelegates != nil {
			return &creds.AddressWithDelegates.AddressCredentials
		}
	}
	return nil
}

// DiagnoseAuthExpiration evaluates Soroban authorization credentials against the current ledger sequence.
// If any entry's signatureExpirationLedger is less than currentLedger, it flags the authorization as expired.
func DiagnoseAuthExpiration(auth []xdr.SorobanAuthorizationEntry, currentLedger uint32, operationIndex int) *AuthFailure {
	if currentLedger == 0 {
		return nil
	}
	for _, entry := range auth {
		addr := getAddressCredentials(entry.Credentials)
		if addr == nil {
			continue
		}
		exp := uint32(addr.SignatureExpirationLedger)
		if exp < currentLedger {
			return NewAuthExpirationFailure(operationIndex, exp, currentLedger)
		}
	}
	return nil
}

// DiagnoseAuthExpirationFromBounds evaluates authorization entries against transaction precondition ledger bounds.
func DiagnoseAuthExpirationFromBounds(auth []xdr.SorobanAuthorizationEntry, lb *xdr.LedgerBounds, operationIndex int) *AuthFailure {
	if lb == nil {
		return nil
	}
	currentLedger := uint32(lb.MinLedger)
	if currentLedger == 0 {
		currentLedger = uint32(lb.MaxLedger)
	}
	return DiagnoseAuthExpiration(auth, currentLedger, operationIndex)
}

// DiagnoseAuthExpirationFromHeader evaluates authorization entries against a ledger header sequence.
func DiagnoseAuthExpirationFromHeader(auth []xdr.SorobanAuthorizationEntry, header *xdr.LedgerHeader, operationIndex int) *AuthFailure {
	if header == nil {
		return nil
	}
	return DiagnoseAuthExpiration(auth, uint32(header.LedgerSeq), operationIndex)
}

// DiagnoseInvokeHostFunctionAuth checks an InvokeHostFunctionOp for expired authorization signatures.
func DiagnoseInvokeHostFunctionAuth(op xdr.InvokeHostFunctionOp, currentLedger uint32, operationIndex int) *AuthFailure {
	return DiagnoseAuthExpiration(op.Auth, currentLedger, operationIndex)
}

// DiagnoseAuthExpirationFromEnvelope checks all InvokeHostFunction operations in an envelope
// against its precondition ledger bounds (or explicit currentLedger if provided).
func DiagnoseAuthExpirationFromEnvelope(env *xdr.TransactionEnvelope, currentLedger uint32) []*AuthFailure {
	if env == nil {
		return nil
	}
	if currentLedger == 0 {
		if lb := env.LedgerBounds(); lb != nil {
			currentLedger = uint32(lb.MinLedger)
			if currentLedger == 0 {
				currentLedger = uint32(lb.MaxLedger)
			}
		}
	}
	if currentLedger == 0 {
		return nil
	}

	var failures []*AuthFailure
	for i, op := range env.Operations() {
		if op.Body.Type == xdr.OperationTypeInvokeHostFunction {
			if hostOp, ok := op.Body.GetInvokeHostFunctionOp(); ok {
				if fail := DiagnoseInvokeHostFunctionAuth(hostOp, currentLedger, i); fail != nil {
					failures = append(failures, fail)
				}
			}
		}
	}
	return failures
}

// init registers the diagnosis function with the lens framework.

// FormatAuthTree renders a SorobanAuthorizedInvocation hierarchy as an indented ASCII tree.
func FormatAuthTree(inv xdr.SorobanAuthorizedInvocation) string {
	var b strings.Builder
	b.WriteString("└── Authorized Call: " + FormatContractCall(inv.Function) + "\n")
	renderSubInvocations(&b, inv.SubInvocations, "    ")
	return strings.TrimRight(b.String(), "\n")
}

// FormatAuthorizationEntry renders a single SorobanAuthorizationEntry's root invocation as an indented ASCII tree.
func FormatAuthorizationEntry(entry xdr.SorobanAuthorizationEntry) string {
	return FormatAuthTree(entry.RootInvocation)
}

// FormatAuthorizationEntries renders multiple SorobanAuthorizationEntry root invocations as indented ASCII trees.
func FormatAuthorizationEntries(entries []xdr.SorobanAuthorizationEntry) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	for i, entry := range entries {
		branch := "├── "
		prefix := "│   "
		if i == len(entries)-1 {
			branch = "└── "
			prefix = "    "
		}
		fmt.Fprintf(&b, "%sAuthorized Call: %s\n", branch, FormatContractCall(entry.RootInvocation.Function))
		renderSubInvocations(&b, entry.RootInvocation.SubInvocations, prefix)
	}
	return strings.TrimRight(b.String(), "\n")
}

func renderSubInvocations(b *strings.Builder, subs []xdr.SorobanAuthorizedInvocation, prefix string) {
	for i, sub := range subs {
		isLast := (i == len(subs)-1)
		branch := "├── "
		nextPrefix := prefix + "│   "
		if isLast {
			branch = "└── "
			nextPrefix = prefix + "    "
		}
		fmt.Fprintf(b, "%s%sSub-Invocation: %s\n", prefix, branch, FormatContractCall(sub.Function))
		if len(sub.SubInvocations) > 0 {
			renderSubInvocations(b, sub.SubInvocations, nextPrefix)
		}
	}
}

// FormatContractCall formats a SorobanAuthorizedFunction into a readable call signature Contract.fn(args).
func FormatContractCall(fn xdr.SorobanAuthorizedFunction) string {
	switch fn.Type {
	case xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeContractFn:
		cFn := fn.ContractFn
		if cFn == nil {
			return "unknown.unknown()"
		}
		contractName := formatContractAddress(cFn.ContractAddress)
		fnName := string(cFn.FunctionName)
		var argStrs []string
		for _, arg := range cFn.Args {
			argStrs = append(argStrs, FormatScValShort(arg))
		}
		return fmt.Sprintf("%s.%s(%s)", contractName, fnName, strings.Join(argStrs, ", "))

	case xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeCreateContractHostFn:
		if fn.CreateContractHostFn == nil {
			return "create_contract(...)"
		}
		return fmt.Sprintf("create_contract(%s)", formatContractIdPreimage(fn.CreateContractHostFn.ContractIdPreimage))

	case xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeCreateContractV2HostFn:
		if fn.CreateContractV2HostFn == nil {
			return "create_contract_v2(...)"
		}
		preimage := formatContractIdPreimage(fn.CreateContractV2HostFn.ContractIdPreimage)
		args := make([]string, 0, len(fn.CreateContractV2HostFn.ConstructorArgs))
		for _, arg := range fn.CreateContractV2HostFn.ConstructorArgs {
			args = append(args, FormatScValShort(arg))
		}
		if len(args) == 0 {
			return fmt.Sprintf("create_contract_v2(%s)", preimage)
		}
		return fmt.Sprintf("create_contract_v2(%s; constructor args: %s)", preimage, strings.Join(args, ", "))

	default:
		return "unknown_function()"
	}
}

// formatContractIdPreimage renders the deployer preimage that determines a
// contract's address: either the deploying address plus salt, or the wrapped
// Stellar asset. This is what makes a create_contract auth entry attributable
// to the account that signed the deployment.
func formatContractIdPreimage(pre xdr.ContractIdPreimage) string {
	if pre.Type == xdr.ContractIdPreimageTypeContractIdPreimageFromAddress && pre.FromAddress != nil {
		deployer := formatContractAddress(pre.FromAddress.Address)
		return fmt.Sprintf("deployer=%s, salt=%s", deployer, hex.EncodeToString(pre.FromAddress.Salt[:]))
	}
	if pre.Type == xdr.ContractIdPreimageTypeContractIdPreimageFromAsset && pre.FromAsset != nil {
		return "asset=" + pre.FromAsset.StringCanonical()
	}
	return "preimage=unknown"
}

func formatContractAddress(addr xdr.ScAddress) string {
	switch addr.Type {
	case xdr.ScAddressTypeScAddressTypeContract:
		if addr.ContractId != nil {
			raw := addr.ContractId[:]
			name := strings.TrimRight(string(raw), "\x00")
			if isCleanIdentifier(name) {
				return name
			}
			if s, err := addr.String(); err == nil && s != "" {
				return s
			}
			return fmt.Sprintf("contract:%x", raw[:4])
		}
	case xdr.ScAddressTypeScAddressTypeAccount:
		if addr.AccountId != nil {
			if s, err := addr.String(); err == nil && s != "" {
				return s
			}
		}
	}
	return "unknown_contract"
}

func isCleanIdentifier(s string) bool {
	if len(s) == 0 || len(s) > 32 {
		return false
	}
	for i, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && r >= '0' && r <= '9') || r == '_' {
			continue
		}
		return false
	}
	return true
}

// FormatScValShort formats an ScVal into a concise human-readable argument string.
func FormatScValShort(v xdr.ScVal) string {
	switch v.Type {
	case xdr.ScValTypeScvBool:
		if v.B != nil {
			return fmt.Sprintf("%t", *v.B)
		}
		return "false"
	case xdr.ScValTypeScvVoid:
		return "()"
	case xdr.ScValTypeScvU32:
		if v.U32 != nil {
			return fmt.Sprintf("%d", *v.U32)
		}
		return "0"
	case xdr.ScValTypeScvI32:
		if v.I32 != nil {
			return fmt.Sprintf("%d", *v.I32)
		}
		return "0"
	case xdr.ScValTypeScvU64:
		if v.U64 != nil {
			return fmt.Sprintf("%d", *v.U64)
		}
		return "0"
	case xdr.ScValTypeScvI64:
		if v.I64 != nil {
			return fmt.Sprintf("%d", *v.I64)
		}
		return "0"
	case xdr.ScValTypeScvTimepoint:
		if v.Timepoint != nil {
			return fmt.Sprintf("%d", *v.Timepoint)
		}
		return "0"
	case xdr.ScValTypeScvDuration:
		if v.Duration != nil {
			return fmt.Sprintf("%d", *v.Duration)
		}
		return "0"
	case xdr.ScValTypeScvU128:
		if v.U128 != nil {
			hi := new(big.Int).SetUint64(uint64(v.U128.Hi))
			lo := new(big.Int).SetUint64(uint64(v.U128.Lo))
			val := new(big.Int).Lsh(hi, 64)
			val.Or(val, lo)
			return val.String()
		}
		return "0"
	case xdr.ScValTypeScvI128:
		if v.I128 != nil {
			hi := new(big.Int).SetInt64(int64(v.I128.Hi))
			lo := new(big.Int).SetUint64(uint64(v.I128.Lo))
			val := new(big.Int).Lsh(hi, 64)
			val.Or(val, lo)
			return val.String()
		}
		return "0"
	case xdr.ScValTypeScvSymbol:
		if v.Sym != nil {
			return string(*v.Sym)
		}
		return "symbol"
	case xdr.ScValTypeScvString:
		if v.Str != nil {
			return string(*v.Str)
		}
		return `""`
	case xdr.ScValTypeScvBytes:
		if v.Bytes != nil {
			b := *v.Bytes
			if len(b) > 8 {
				return hex.EncodeToString(b[:8]) + "…"
			}
			return hex.EncodeToString(b)
		}
		return "0x"
	case xdr.ScValTypeScvAddress:
		if v.Address != nil {
			return formatContractAddress(*v.Address)
		}
		return "address"
	case xdr.ScValTypeScvVec:
		if v.Vec != nil && *v.Vec != nil {
			elems := **v.Vec
			if len(elems) == 0 {
				return "[]"
			}
			parts := make([]string, 0, len(elems))
			for _, e := range elems {
				parts = append(parts, FormatScValShort(e))
			}
			return "[" + strings.Join(parts, ", ") + "]"
		}
		return "[]"
	case xdr.ScValTypeScvMap:
		return "{...}"
	case xdr.ScValTypeScvContractInstance:
		return "(instance)"
	case xdr.ScValTypeScvLedgerKeyContractInstance:
		return "(instance)"
	case xdr.ScValTypeScvLedgerKeyNonce:
		return "(nonce)"
	default:
		return "..."
	}
}

// init registers the diagnosis function with the lens framework.
func init() {
	_ = AuthFailure{}
}

// maxAuthTreeDepth bounds the recursion of AuthorizationEntryNode. The XDR
// decoder already limits nesting, but a Node builder is also reachable with
// hand-built values, so it carries its own guard.
const maxAuthTreeDepth = 64

// approxLedgerCloseSeconds is the nominal Stellar ledger close time. It is
// used only to turn a ledger distance into an approximate duration.
const approxLedgerCloseSeconds = 5

// AddressCredentialInfo is the decoded content of a SorobanAddressCredentials
// value: who authorised the call, the replay-protection nonce and the last
// ledger at which the signature is still valid.
type AddressCredentialInfo struct {
	// Kind is "address", "address_v2" or "address_with_delegates".
	Kind string `json:"kind"`
	// Address is the strkey of the authorising account or contract.
	Address string `json:"address,omitempty"`
	// Nonce is the authorization nonce; it must be unused for Address.
	Nonce int64 `json:"nonce"`
	// SignatureExpirationLedger is the last ledger the signature is valid for.
	SignatureExpirationLedger uint32 `json:"signatureExpirationLedger"`
	// Signed reports whether a signature value is attached. Entries produced
	// by simulation carry a void signature until they are signed.
	Signed bool `json:"signed"`
}

// DescribeAddressCredentials decodes the address credentials of an
// authorization entry. It returns false for source-account credentials, which
// carry no nonce or expiration, and for unknown credential types.
func DescribeAddressCredentials(creds xdr.SorobanCredentials) (AddressCredentialInfo, bool) {
	ac := getAddressCredentials(creds)
	if ac == nil {
		return AddressCredentialInfo{}, false
	}
	info := AddressCredentialInfo{
		Nonce:                     int64(ac.Nonce),
		SignatureExpirationLedger: uint32(ac.SignatureExpirationLedger),
		Signed:                    ac.Signature.Type != xdr.ScValTypeScvVoid,
	}
	switch creds.Type {
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddress:
		info.Kind = "address"
	case xdr.SorobanCredentialsTypeSorobanCredentialsAddressV2:
		info.Kind = "address_v2"
	default:
		info.Kind = "address_with_delegates"
	}
	if s, err := ac.Address.String(); err == nil {
		info.Address = s
	}
	return info, true
}

// Summary renders the credentials as one line.
func (i AddressCredentialInfo) Summary() string {
	signed := "unsigned"
	if i.Signed {
		signed = "signed"
	}
	return fmt.Sprintf("%s %s, nonce %d, signature expires at ledger %d (%s)",
		i.Kind, i.Address, i.Nonce, i.SignatureExpirationLedger, signed)
}

// FormatSignatureExpiration renders a signature expiration ledger. With a
// non-zero reference ledger it also states how far the expiration is from it,
// with an approximate duration based on the nominal five second ledger close
// time, for example "ledger 100 (expired 33 ledgers (~2m45s) before ledger 133)".
func FormatSignatureExpiration(expiry, reference uint32) string {
	base := fmt.Sprintf("ledger %d", expiry)
	if reference == 0 {
		return base
	}
	dist := func(n uint32) string {
		d := time.Duration(n) * approxLedgerCloseSeconds * time.Second
		return fmt.Sprintf("%d ledgers (~%s)", n, d)
	}
	switch {
	case expiry < reference:
		return fmt.Sprintf("%s (expired %s before ledger %d)", base, dist(reference-expiry), reference)
	case expiry == reference:
		return fmt.Sprintf("%s (last valid ledger is ledger %d)", base, reference)
	default:
		return fmt.Sprintf("%s (%s after ledger %d)", base, dist(expiry-reference), reference)
	}
}

// AuthExpirationWarnings returns one warning for every address-credential
// entry whose signature expires before firstValidLedger, the lowest ledger the
// transaction can be included in. Such an entry can never verify, whatever
// ledger the transaction lands in. A zero firstValidLedger yields no warnings.
func AuthExpirationWarnings(auth []xdr.SorobanAuthorizationEntry, firstValidLedger uint32) []string {
	if firstValidLedger == 0 {
		return nil
	}
	var warnings []string
	for i, entry := range auth {
		info, ok := DescribeAddressCredentials(entry.Credentials)
		if !ok || info.SignatureExpirationLedger >= firstValidLedger {
			continue
		}
		warnings = append(warnings, fmt.Sprintf(
			"authorization entry %d for %s (nonce %d): signature expires at ledger %d, before the transaction's first valid ledger %d; re-sign the entry with a later expiration",
			i, info.Address, info.Nonce, info.SignatureExpirationLedger, firstValidLedger))
	}
	return warnings
}

// AuthorizationEntryNode builds a Node tree for a SorobanAuthorizationEntry:
// a Credentials struct (type, address, nonce and signature expiration for
// address credentials) and a RootInvocation struct whose SubInvocations list
// nests recursively. referenceLedger, when non-zero, annotates the signature
// expiration relative to that ledger. It returns nil for a nil entry.
func AuthorizationEntryNode(entry *xdr.SorobanAuthorizationEntry, referenceLedger uint32) *Node {
	if entry == nil {
		return nil
	}
	return &Node{
		Kind:     KindStruct,
		TypeName: "SorobanAuthorizationEntry",
		Children: []*Node{
			credentialsNode(entry.Credentials, referenceLedger),
			invocationNode("RootInvocation", entry.RootInvocation, 0),
		},
	}
}

func credentialsNode(creds xdr.SorobanCredentials, referenceLedger uint32) *Node {
	n := &Node{Name: "Credentials", Kind: KindStruct, TypeName: "SorobanCredentials"}
	info, ok := DescribeAddressCredentials(creds)
	if !ok {
		kind := "unknown"
		note := ""
		if creds.Type == xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
			kind = "source_account"
			note = "authorized by the transaction source account; no nonce or signature expiration"
		}
		n.Children = []*Node{{Name: "Type", Kind: KindScalar, Value: kind, Note: note}}
		return n
	}
	n.Children = []*Node{
		{Name: "Type", Kind: KindScalar, Value: info.Kind},
		{Name: "Address", Kind: KindScalar, Value: info.Address},
		{Name: "Nonce", Kind: KindScalar, Value: info.Nonce, Note: "replay-protection nonce; must not have been used before by this address"},
		{Name: "SignatureExpirationLedger", Kind: KindScalar, Value: uint64(info.SignatureExpirationLedger), Note: FormatSignatureExpiration(info.SignatureExpirationLedger, referenceLedger)},
		{Name: "Signed", Kind: KindScalar, Value: info.Signed},
	}
	return n
}

func invocationNode(name string, inv xdr.SorobanAuthorizedInvocation, depth int) *Node {
	n := &Node{Name: name, Kind: KindStruct, TypeName: "SorobanAuthorizedInvocation"}
	n.Children = append(n.Children, &Node{Name: "Call", Kind: KindScalar, Value: FormatContractCall(inv.Function)})
	if fn := inv.Function.ContractFn; fn != nil && inv.Function.Type == xdr.SorobanAuthorizedFunctionTypeSorobanAuthorizedFunctionTypeContractFn {
		contract := formatContractAddress(fn.ContractAddress)
		if s, err := fn.ContractAddress.String(); err == nil && s != "" {
			contract = s
		}
		args := &Node{Name: "Args", Kind: KindList}
		for _, arg := range fn.Args {
			args.Children = append(args.Children, &Node{Kind: KindScalar, Value: FormatScValShort(arg)})
		}
		n.Children = append(n.Children,
			&Node{Name: "Contract", Kind: KindScalar, Value: contract},
			&Node{Name: "Function", Kind: KindScalar, Value: string(fn.FunctionName)},
			args,
		)
	}
	subs := &Node{Name: "SubInvocations", Kind: KindList}
	if depth >= maxAuthTreeDepth {
		if len(inv.SubInvocations) > 0 {
			subs.Children = append(subs.Children, &Node{Kind: KindScalar, Value: "…truncated"})
		}
	} else {
		for _, sub := range inv.SubInvocations {
			subs.Children = append(subs.Children, invocationNode("", sub, depth+1))
		}
	}
	n.Children = append(n.Children, subs)
	return n
}

// decorateAuthorizationEntry annotates a decoded SorobanAuthorizationEntry
// with a credential summary and its invocation tree.
func decorateAuthorizationEntry(n *Node, v any) {
	entry, ok := v.(xdr.SorobanAuthorizationEntry)
	if !ok {
		return
	}
	if c := n.Child("Credentials"); c != nil {
		if info, ok := DescribeAddressCredentials(entry.Credentials); ok {
			c.Note = info.Summary()
		} else if entry.Credentials.Type == xdr.SorobanCredentialsTypeSorobanCredentialsSourceAccount {
			c.Note = "source account credentials: authorized by the transaction source account"
		}
	}
	tree := &Node{Name: "InvocationTree", Kind: KindList}
	for _, line := range strings.Split(FormatAuthTree(entry.RootInvocation), "\n") {
		tree.Children = append(tree.Children, &Node{Kind: KindScalar, Value: line})
	}
	n.Children = append(n.Children, tree)
}
