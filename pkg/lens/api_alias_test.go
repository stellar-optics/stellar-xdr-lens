package lens

import (
	context "context"
	xdr "github.com/stellar/go-stellar-sdk/xdr"
	io "io"
	time "time"
)

// Compatibility aliases for package-internal tests. Production code uses
// the unexported implementations; these names exist only while testing.

func AccountBuyingLiabilities(entry *xdr.AccountEntry) int64 { return accountBuyingLiabilities(entry) }

type AccountFlagsDiff = accountFlagsDiff

type AccountMergeFailure = accountMergeFailure

func AccountReserveRequirement(entry *xdr.AccountEntry, baseReserve uint32) int64 {
	return accountReserveRequirement(entry, baseReserve)
}

func AccountSellingLiabilities(entry *xdr.AccountEntry) int64 {
	return accountSellingLiabilities(entry)
}

func AccountSponsorshipCounts(entry *xdr.AccountEntry) (sponsoring, sponsored uint32) {
	return accountSponsorshipCounts(entry)
}

type AddressCredentialInfo = addressCredentialInfo

func AllReasons() []Reason { return allReasons() }

func AnalyzeAccountSigners(left, right *xdr.AccountEntry) signerQuorumAnalysis {
	return analyzeAccountSigners(left, right)
}

func AnnotateJSONError(data []byte, path string, err error) error {
	return annotateJSONError(data, path, err)
}

type AssetDetails = assetDetails

func AuthorizationEntryNode(entry *xdr.SorobanAuthorizationEntry, referenceLedger uint32) *Node {
	return authorizationEntryNode(entry, referenceLedger)
}

type AutoRestoredEntry = autoRestoredEntry

func AvailableBalance(balance, sellingLiabilities, reserveRequirement int64) int64 {
	return internalAvailableBalance(balance, sellingLiabilities, reserveRequirement)
}

type BalanceDiagnosis = balanceDiagnosis

type BatchDiffSummary = batchDiffSummary

func BuildClaimPredicate(spec any) (xdr.ClaimPredicate, error) {
	return internalBuildClaimPredicate(spec)
}

func BuildClaimableBalanceOp(spec map[string]any) (*xdr.CreateClaimableBalanceOp, error) {
	return internalBuildClaimableBalanceOp(spec)
}

func BuildFeeBumpTransaction(spec *txSpec) (xdr.FeeBumpTransaction, error) {
	return buildFeeBumpTransaction(spec)
}

func BuildOperation(spec map[string]any) (xdr.Operation, error) { return internalBuildOperation(spec) }

func BuildSorobanAuthorizationEntry(spec map[string]any) (*xdr.SorobanAuthorizationEntry, error) {
	return buildSorobanAuthorizationEntry(spec)
}

func BuildTransaction(spec *txSpec) (xdr.Transaction, error) { return buildTransaction(spec) }

func BuildTransactionEnvelope(spec *txSpec) (xdr.TransactionEnvelope, error) {
	return buildTransactionEnvelope(spec)
}

func BuildTransactionV0(spec *txSpec) (xdr.TransactionV0, error) { return buildTransactionV0(spec) }

func BytesToHex(b []byte) string { return bytesToHex(b) }

func CalculateNetBalanceDeltas(meta *xdr.TransactionMeta) ([]BalanceDelta, error) {
	return calculateNetBalanceDeltas(meta)
}

func CanonicalEncode(val any) ([]byte, error) { return canonicalEncode(val) }

func CanonicalEncodeBase64(val any) (string, error) { return canonicalEncodeBase64(val) }

type CanonicalValidationError = canonicalValidationError

func CanonicalizeXDR(data []byte) ([]byte, error) { return canonicalizeXDR(data) }

const CategoryConsensus = categoryConsensus

const CategoryHistory = categoryHistory

const CategoryLedger = categoryLedger

const CategoryLedgerEntry = categoryLedgerEntry

const CategoryOverlay = categoryOverlay

const CategoryPrimitive = categoryPrimitive

const CategorySoroban = categorySoroban

const CategoryStateArchival = categoryStateArchival

const CategoryTransaction = categoryTransaction

func ChangeTrustOpSchema() *SchemaRule { return changeTrustOpSchema() }

func CheckCanonicalEncoding(raw []byte, val any) error { return checkCanonicalEncoding(raw, val) }

func ClaimableBalanceReserve(claimantCount int) int64 { return claimableBalanceReserve(claimantCount) }

type ClaimablePredicateContext = claimablePredicateContext

type ClaimablePredicateDiagnosis = claimablePredicateDiagnosis

type ContractSpec = contractSpec

func CorrelateTrap(res *xdr.TransactionResult, meta *xdr.TransactionMeta) (*trappedReason, error) {
	return correlateTrap(res, meta)
}

func DecodeAsContext(ctx context.Context, payload, typeName string) (*Value, error) {
	return decodeAsContext(ctx, payload, typeName)
}

func DecodeContext(ctx context.Context, payload string) (*Value, error) {
	return decodeContext(ctx, payload)
}

type DecodeDiagnostic = decodeDiagnostic

func DecodeMultiStreamString(s string, opts ...MultiStreamOption) ([]*Value, error) {
	return decodeMultiStreamString(s, opts...)
}

func DecodeSACAsset(preimage xdr.ContractIdPreimage) (*xdr.Asset, bool) {
	return decodeSACAsset(preimage)
}

func DecodeTrapFromMeta(meta *xdr.TransactionMeta) (*trappedReason, error) {
	return decodeTrapFromMeta(meta)
}

func DecodeTrapReason(events []xdr.DiagnosticEvent) (*trappedReason, error) {
	return decodeTrapReason(events)
}

const DefaultBufferSize = defaultBufferSize

const DefaultMaxRecordSize = defaultMaxRecordSize

const DefaultStdinPipeBuffer = defaultStdinPipeBuffer

func DescribeAddressCredentials(creds xdr.SorobanCredentials) (addressCredentialInfo, bool) {
	return describeAddressCredentials(creds)
}

func DescribeAssetValue(v *Value, networkPassphrase string) (*assetDetails, error) {
	return describeAssetValue(v, networkPassphrase)
}

func DescribeDataValue(b []byte) (display string, textual bool) { return describeDataValue(b) }

func DetectContext(ctx context.Context, payload string) ([]Candidate, error) {
	return detectContext(ctx, payload)
}

func DetectHex(hexStr string) ([]Candidate, error) { return detectHex(hexStr) }

type DexOfferCrossSelf = dexOfferCrossSelf

func DiagnoseAccountMergeFailure(source, dest, code string) *accountMergeFailure {
	return diagnoseAccountMergeFailure(source, dest, code)
}

func DiagnoseAuthExpiration(auth []xdr.SorobanAuthorizationEntry, currentLedger uint32, operationIndex int) *AuthFailure {
	return diagnoseAuthExpiration(auth, currentLedger, operationIndex)
}

func DiagnoseAuthExpirationFromBounds(auth []xdr.SorobanAuthorizationEntry, lb *xdr.LedgerBounds, operationIndex int) *AuthFailure {
	return diagnoseAuthExpirationFromBounds(auth, lb, operationIndex)
}

func DiagnoseAuthExpirationFromEnvelope(env *xdr.TransactionEnvelope, currentLedger uint32) []*AuthFailure {
	return diagnoseAuthExpirationFromEnvelope(env, currentLedger)
}

func DiagnoseAuthExpirationFromHeader(auth []xdr.SorobanAuthorizationEntry, header *xdr.LedgerHeader, operationIndex int) *AuthFailure {
	return diagnoseAuthExpirationFromHeader(auth, header, operationIndex)
}

func DiagnoseAuthFailure(opResult xdr.OperationResult, operationIndex int) *AuthFailure {
	return diagnoseAuthFailure(opResult, operationIndex)
}

func DiagnoseBalance(entry *xdr.AccountEntry, baseReserve uint32, amountToSpend int64) (*balanceDiagnosis, error) {
	return diagnoseBalance(entry, baseReserve, amountToSpend)
}

func DiagnoseBalanceFromValue(v *Value, baseReserve uint32, amountToSpend int64) (*balanceDiagnosis, error) {
	return diagnoseBalanceFromValue(v, baseReserve, amountToSpend)
}

func DiagnoseBumpSequence(txSeq int64, bumpTo xdr.SequenceNumber, code xdr.BumpSequenceResultCode) string {
	return diagnoseBumpSequence(txSeq, bumpTo, code)
}

func DiagnoseChangeTrustFailure(op *xdr.ChangeTrustOp, code xdr.ChangeTrustResultCode) string {
	return diagnoseChangeTrustFailure(op, code)
}

func DiagnoseClaimablePredicate(predicate xdr.ClaimPredicate, context claimablePredicateContext) (*claimablePredicateDiagnosis, error) {
	return diagnoseClaimablePredicate(predicate, context)
}

func DiagnoseCreateAccount(op *xdr.CreateAccountOp, res *xdr.CreateAccountResult) string {
	return diagnoseCreateAccount(op, res)
}

func DiagnoseDexOfferCrossSelf(opResult xdr.OperationResult, operationIndex int) (*dexOfferCrossSelf, error) {
	return diagnoseDexOfferCrossSelf(opResult, operationIndex)
}

func DiagnoseFeeBump(env *xdr.TransactionEnvelope, res *xdr.TransactionResult) (*feeBumpDiagnosis, error) {
	return diagnoseFeeBump(env, res)
}

func DiagnoseFeeBumpFromValues(envelopeVal *Value, resultVal *Value) (*feeBumpDiagnosis, error) {
	return diagnoseFeeBumpFromValues(envelopeVal, resultVal)
}

func DiagnoseManageOffer(selling, buying xdr.Asset, price xdr.Price, offerAmount xdr.Int64, offerID xdr.Int64, code string) string {
	return diagnoseManageOffer(selling, buying, price, offerAmount, offerID, code)
}

func DiagnoseMissingFootprint(missingKeys []string) (*simulationDiagnosis, error) {
	return diagnoseMissingFootprint(missingKeys)
}

func DiagnosePathPaymentInefficiency(sendAsset xdr.Asset, path []xdr.Asset, destAsset xdr.Asset) *pathInefficiencyDiagnosis {
	return diagnosePathPaymentInefficiency(sendAsset, path, destAsset)
}

func DiagnosePathPaymentSlippage(op xdr.Operation, opIndex int, opRes xdr.OperationResult) *PathPaymentSlippageDiagnosis {
	return diagnosePathPaymentSlippage(op, opIndex, opRes)
}

func DiagnosePathPaymentStrictReceive(op xdr.PathPaymentStrictReceiveOp, opIndex int, code string) *PathPaymentSlippageDiagnosis {
	return diagnosePathPaymentStrictReceive(op, opIndex, code)
}

func DiagnosePathPaymentStrictSend(op xdr.PathPaymentStrictSendOp, opIndex int, code string) *PathPaymentSlippageDiagnosis {
	return diagnosePathPaymentStrictSend(op, opIndex, code)
}

func DiagnosePaymentFailure(op *xdr.PaymentOp, code xdr.PaymentResultCode) string {
	return diagnosePaymentFailure(op, code)
}

func DiagnosePoolDeposit(op *xdr.LiquidityPoolDepositOp, code xdr.LiquidityPoolDepositResultCode) string {
	return diagnosePoolDeposit(op, code)
}

func DiagnosePoolWithdraw(op *xdr.LiquidityPoolWithdrawOp, code xdr.LiquidityPoolWithdrawResultCode) string {
	return diagnosePoolWithdraw(op, code)
}

func DiagnoseProtocolUpgrade(previous, current *xdr.LedgerHeader, result *xdr.TransactionResult) (*protocolUpgradeDiagnosis, error) {
	return diagnoseProtocolUpgrade(previous, current, result)
}

func DiagnoseResourceExhaustion(cpuUsed, cpuLimit, memUsed, memLimit uint64) (*simulationDiagnosis, error) {
	return diagnoseResourceExhaustion(cpuUsed, cpuLimit, memUsed, memLimit)
}

func DiagnoseResourceFailure(result *xdr.TransactionResult) (*resourceFailureDiagnosis, error) {
	return diagnoseResourceFailure(result)
}

func DiagnoseRevokeSponsorship(op *xdr.RevokeSponsorshipOp, code xdr.RevokeSponsorshipResultCode) string {
	return diagnoseRevokeSponsorship(op, code)
}

func DiagnoseSetOptions(op *xdr.SetOptionsOp, code xdr.SetOptionsResultCode) string {
	return diagnoseSetOptions(op, code)
}

func DiagnoseSetOptionsFromSource(source string, op *xdr.SetOptionsOp, code xdr.SetOptionsResultCode) string {
	return diagnoseSetOptionsFromSource(source, op, code)
}

func DiagnoseSetTrustLineFlags(op xdr.SetTrustLineFlagsOp, opIndex int, code string) *setTrustLineFlagsDiagnosis {
	return diagnoseSetTrustLineFlags(op, opIndex, code)
}

func DiagnoseSetTrustLineFlagsOperation(op xdr.Operation, opIndex int, opRes xdr.OperationResult) *setTrustLineFlagsDiagnosis {
	return diagnoseSetTrustLineFlagsOperation(op, opIndex, opRes)
}

func DiagnoseSignatures(entry *xdr.AccountEntry, signatures []xdr.DecoratedSignature, requiredThreshold uint8) (*signatureDiagnosis, error) {
	return diagnoseSignatures(entry, signatures, requiredThreshold)
}

func DiagnoseSignaturesForLevel(entry *xdr.AccountEntry, signatures []xdr.DecoratedSignature, level string) (*signatureDiagnosis, error) {
	return diagnoseSignaturesForLevel(entry, signatures, level)
}

func DiagnoseSignaturesFromValues(envelopeVal *Value, accountVal *Value) (*signatureDiagnosis, error) {
	return diagnoseSignaturesFromValues(envelopeVal, accountVal)
}

func DiagnoseSimulationError(errMsg string) (*simulationDiagnosis, error) {
	return diagnoseSimulationError(errMsg)
}

func DiagnoseSponsorship(envelope *xdr.TransactionEnvelope, result *xdr.TransactionResult) (*sponsorshipDiagnosis, error) {
	return diagnoseSponsorship(envelope, result)
}

func DiagnoseStateArchivalOp(opType string, extendTo uint32, code string) string {
	return diagnoseStateArchivalOp(opType, extendTo, code)
}

func DiagnoseTimeboundFailure(env *xdr.TransactionEnvelope) *timeboundFailure {
	return diagnoseTimeboundFailure(env)
}

func DiagnoseTransactionSignatures(env *xdr.TransactionEnvelope, entry *xdr.AccountEntry) (*signatureDiagnosis, error) {
	return diagnoseTransactionSignatures(env, entry)
}

func DiagnoseTrustlineFailure(opResult xdr.OperationResult, operationIndex int) *trustlineFailure {
	return diagnoseTrustlineFailure(opResult, operationIndex)
}

func DiagnoseTrustlineSpend(entry *xdr.TrustLineEntry, amountToSpend int64) (*balanceDiagnosis, error) {
	return diagnoseTrustlineSpend(entry, amountToSpend)
}

type DiagnosticDetail = diagnosticDetail

type DiagnosticError = diagnosticError

type DiagnosticEventTimestamp = diagnosticEventTimestamp

const DiagnosticKindContract = diagnosticKindContract

const DiagnosticKindCoreMetrics = diagnosticKindCoreMetrics

const DiagnosticKindError = diagnosticKindError

const DiagnosticKindFnCall = diagnosticKindFnCall

const DiagnosticKindFnReturn = diagnosticKindFnReturn

const DiagnosticKindLog = diagnosticKindLog

const DiagnosticKindSystem = diagnosticKindSystem

type DiagnosticReason = diagnosticReason

type DiagnosticStage = diagnosticStage

func DiffAccountSigners(left, right *xdr.AccountEntry) signerQuorumAnalysis {
	return diffAccountSigners(left, right)
}

func DiffBase64(leftPayload, rightPayload, typeName string) (*DiffResult, error) {
	return diffBase64(leftPayload, rightPayload, typeName)
}

func DiffClaimPredicate(left, right xdr.ClaimPredicate) []predicateChange {
	return diffClaimPredicate(left, right)
}

func DiffContext(ctx context.Context, left, right *Value) (*DiffResult, error) {
	return diffContext(ctx, left, right)
}

func DiffContractEvents(left, right []xdr.ContractEvent) (*DiffResult, error) {
	return diffContractEvents(left, right)
}

func DiffDecoratedSignatures(left, right []xdr.DecoratedSignature) (*internalSignerSetDiff, error) {
	return diffDecoratedSignatures(left, right)
}

func DiffEnvelopeFootprints(left, right *xdr.TransactionEnvelope) (*FootprintDiff, error) {
	return diffEnvelopeFootprints(left, right)
}

func DiffEnvelopeResult(envelope *xdr.TransactionEnvelope, result *xdr.TransactionResult) (*envelopeResultDiff, error) {
	return diffEnvelopeResult(envelope, result)
}

func DiffEnvelopeResultBase64(envelopePayload, resultPayload string) (*envelopeResultDiff, error) {
	return diffEnvelopeResultBase64(envelopePayload, resultPayload)
}

func DiffFootprintKeys(left, right []xdr.LedgerKey) (*FootprintKeySetDiff, error) {
	return diffFootprintKeys(left, right)
}

func DiffLedgerBatch(left, right *xdr.LedgerCloseMetaBatch) *batchDiffSummary {
	return diffLedgerBatch(left, right)
}

func DiffScVal(left, right xdr.ScVal) (*DiffResult, error) { return internalDiffScVal(left, right) }

type DiffSection = diffSection

func DiffSemantic(left, right *Value) (*DiffResult, error) { return diffSemantic(left, right) }

func DiffSignerKeys(left, right []xdr.SignerKey) (*internalSignerSetDiff, error) {
	return diffSignerKeys(left, right)
}

func DiffSigners(left, right []xdr.Signer) (*internalSignerSetDiff, error) {
	return diffSigners(left, right)
}

func DiffSorobanFootprints(left, right *xdr.SorobanTransactionData) (*FootprintDiff, error) {
	return diffSorobanFootprints(left, right)
}

func DiffWithOptionsContext(ctx context.Context, left, right *Value, options DiffOptions) (*DiffResult, error) {
	return diffWithOptionsContext(ctx, left, right, options)
}

func EncodeScValBase64(input any) (string, error) { return encodeScValBase64(input) }

func EncodeTransactionEnvelopeBase64(spec *txSpec) (string, error) {
	return encodeTransactionEnvelopeBase64(spec)
}

func EnrichContractExecutableWithAsset(exec xdr.ContractExecutable, asset xdr.Asset, networkPassphrase string) (note string, contractID string, ok bool) {
	return enrichContractExecutableWithAsset(exec, asset, networkPassphrase)
}

func EnrichDiagnosticEventWithTimestamp(event xdr.DiagnosticEvent, ledgerSeq uint32, closeTime int64) *diagnosticEventTimestamp {
	return enrichDiagnosticEventWithTimestamp(event, ledgerSeq, closeTime)
}

func EnrichSACExecutable(asset xdr.Asset, networkPassphrase string) (note string, contractID string, err error) {
	return enrichSACExecutable(asset, networkPassphrase)
}

type EnvelopeResultDiff = envelopeResultDiff

var ErrEmptyMultiStream = errEmptyMultiStream

var ErrEmptyYAML = errEmptyYAML

var ErrInvalidJSON = errInvalidJSON

var ErrInvalidPrecondition = errInvalidPrecondition

var ErrInvalidScVal = errInvalidScVal

var ErrInvalidWASMMagic = errInvalidWASMMagic

var ErrInvalidXDRLength = errInvalidXDRLength

var ErrInvalidYAML = errInvalidYAML

var ErrMalformedJSON = errMalformedJSON

var ErrMisalignedXDR = errMisalignedXDR

var ErrMissingXDRData = errMissingXDRData

var ErrNoRawBytes = errNoRawBytes

var ErrNoWASMFound = errNoWASMFound

var ErrNonCanonicalBool = errNonCanonicalBool

var ErrPathNotFound = errPathNotFound

var ErrStreamClosed = errStreamClosed

var ErrUnsupportedWASMVersion = errUnsupportedWASMVersion

type ErrorKind = errorKind

const ErrorKindEmptyInput = errorKindEmptyInput

const ErrorKindFunctionNotFound = errorKindFunctionNotFound

const ErrorKindInvalidArgument = errorKindInvalidArgument

const ErrorKindInvalidBase64 = errorKindInvalidBase64

const ErrorKindInvalidContractSpec = errorKindInvalidContractSpec

const ErrorKindInvalidNetworkPassphrase = errorKindInvalidNetworkPassphrase

const ErrorKindInvalidWasm = errorKindInvalidWasm

const ErrorKindInvalidXDR = errorKindInvalidXDR

const ErrorKindMalformedAsset = errorKindMalformedAsset

const ErrorKindMalformedWASM = errorKindMalformedWASM

const ErrorKindNoContractSpecSection = errorKindNoContractSpecSection

const ErrorKindNoMatch = errorKindNoMatch

const ErrorKindNotAsset = errorKindNotAsset

const ErrorKindNotWASM = errorKindNotWASM

const ErrorKindTypeNotFound = errorKindTypeNotFound

const ErrorKindUnknownType = errorKindUnknownType

const ErrorKindUnsupportedType = errorKindUnsupportedType

func EstimateTTLExpiry(liveUntilLedgerSeq uint32) (time.Time, bool) {
	return estimateTTLExpiry(liveUntilLedgerSeq)
}

func ExplainHostErrorCode(code xdr.ScErrorCode) Reason { return explainHostErrorCode(code) }

func ExplainProtocol21Code(codeOrConstant string) (Reason, bool) {
	return explainProtocol21Code(codeOrConstant)
}

func ExplainResources(value *Value, limits resourceLimits) (*ResourceBreakdown, error) {
	return explainResources(value, limits)
}

func ExplainSimulationResponse(resp *SimulationResponse) (*simulationExplanation, error) {
	return explainSimulationResponse(resp)
}

const ExportKindGlobal = exportKindGlobal

const ExportKindMemory = exportKindMemory

const ExportKindTable = exportKindTable

func ExtractDiagnosticEvents(meta *xdr.TransactionMeta) []xdr.DiagnosticEvent {
	return extractDiagnosticEvents(meta)
}

func ExtractRawBytes(v *Value, path string) ([]byte, string, error) { return extractRawBytes(v, path) }

func ExtractWasmContractSpec(wasmData []byte) ([]byte, error) {
	return extractWasmContractSpec(wasmData)
}

type FailureStage = failureStage

type FeeBumpDiagnosis = feeBumpDiagnosis

type FeeBumpSpec = feeBumpSpec

type FeeBumpStage = feeBumpStage

const FeeBumpStageInner = feeBumpStageInner

const FeeBumpStageNone = feeBumpStageNone

const FeeBumpStageNotFeeBump = feeBumpStageNotFeeBump

const FeeBumpStageOuter = feeBumpStageOuter

func FindJSONPathLocation(data []byte, path string) (jSONPosition, error) {
	return findJSONPathLocation(data, path)
}

func FindOffsetPosition(data []byte, offset int64) jSONPosition {
	return findOffsetPosition(data, offset)
}

type FootprintByteCalculator = footprintByteCalculator

type FootprintBytes = footprintBytes

type FootprintKeyBytes = footprintKeyBytes

func FormatAsset(a xdr.Asset) string { return internalFormatAsset(a) }

func FormatAuthorizationEntry(entry xdr.SorobanAuthorizationEntry) string {
	return formatAuthorizationEntry(entry)
}

func FormatContractCall(fn xdr.SorobanAuthorizedFunction) string { return formatContractCall(fn) }

func FormatContractEvent(event *xdr.ContractEvent) string { return formatContractEvent(event) }

func FormatContractSpec(entries []xdr.ScSpecEntry) string { return formatContractSpec(entries) }

func FormatDiagnostic(data []byte, err error) string { return formatDiagnostic(data, err) }

func FormatDiagnosticEvent(event xdr.DiagnosticEvent) string { return formatDiagnosticEvent(event) }

func FormatLedgerBoundsDuration(lb xdr.LedgerBounds) string { return formatLedgerBoundsDuration(lb) }

func FormatSACContractIDNote(asset xdr.Asset, networkPassphrase string) (string, error) {
	return formatSACContractIDNote(asset, networkPassphrase)
}

func FormatSACNote(asset xdr.Asset) string { return formatSACNote(asset) }

func FormatSignatureExpiration(expiry, reference uint32) string {
	return formatSignatureExpiration(expiry, reference)
}

func FormatTimeBoundsDuration(tb xdr.TimeBounds) string { return formatTimeBoundsDuration(tb) }

func FormatTtlRemaining(liveUntil uint32, currentLedger uint32) string {
	return formatTtlRemaining(liveUntil, currentLedger)
}

const FramingAuto = framingAuto

const FramingBase64Lines = framingBase64Lines

const FramingLengthPrefixed = framingLengthPrefixed

const FramingRecordMarking = framingRecordMarking

func GenerateSnippet(data []byte, pos jSONPosition, pointerLen int) string {
	return generateSnippet(data, pos, pointerLen)
}

func HasLintErrors(issues []LintIssue) bool { return hasLintErrors(issues) }

const HostFunctionCreateContract = hostFunctionCreateContract

const HostFunctionUploadContractWasm = hostFunctionUploadContractWasm

func IsCanonicalXDR(data []byte) bool { return isCanonicalXDR(data) }

func IsProtocol21Code(codeOrConstant string) bool { return isProtocol21Code(codeOrConstant) }

func IsolateFailure(res *xdr.TransactionResult, env *xdr.TransactionEnvelope) (*isolatedFailure, error) {
	return isolateFailure(res, env)
}

func IsolateResult(res *xdr.TransactionResult) (*isolatedFailure, error) { return isolateResult(res) }

type IsolatedFailure = isolatedFailure

func IterateLedgerBatch(batch *xdr.LedgerCloseMetaBatch, fn func(seq uint32, meta xdr.LedgerCloseMeta) error) error {
	return iterateLedgerBatch(batch, fn)
}

type JSONPosition = jSONPosition

func JSONToYAML(jsonData []byte) ([]byte, error) { return jSONToYAML(jsonData) }

type LedgerBoundsSpec = ledgerBoundsSpec

const LedgerEntryCreated = ledgerEntryCreated

const LedgerEntryDeleted = ledgerEntryDeleted

type LedgerEntryTransition = ledgerEntryTransition

type LedgerEntryTransitionType = ledgerEntryTransitionType

const LedgerEntryUnknown = ledgerEntryUnknown

const LedgerEntryUpdated = ledgerEntryUpdated

func LedgerToDuration(ledgers uint32) time.Duration { return ledgerToDuration(ledgers) }

func LintEnvelope(env *xdr.TransactionEnvelope, configs ...LintConfig) []LintIssue {
	return internalLintEnvelope(env, configs...)
}

func LintEnvelopeWithOptions(env *xdr.TransactionEnvelope, opts lintOptions) []LintIssue {
	return lintEnvelopeWithOptions(env, opts)
}

type LintOptions = lintOptions

type MultiStreamDecoder = multiStreamDecoder

func MustParseScVal(input any) xdr.ScVal { return mustParseScVal(input) }

func NetBalanceMathNote(d BalanceDelta) string { return netBalanceMathNote(d) }

func NewAuthExpirationFailure(operationIndex int, expiredLedger, currentLedger uint32) *AuthFailure {
	return newAuthExpirationFailure(operationIndex, expiredLedger, currentLedger)
}

func NewAuthFailure(failureKind string, operationIndex int, missingAuthenticator, nonceExpiry, summary, hint string) *AuthFailure {
	return newAuthFailure(failureKind, operationIndex, missingAuthenticator, nonceExpiry, summary, hint)
}

func NewClaimantV0(destination string, predicate xdr.ClaimPredicate) (xdr.Claimant, error) {
	return newClaimantV0(destination, predicate)
}

func NewContractSpec() *contractSpec { return newContractSpec() }

func NewDexOfferCrossSelf(operationIndex int, offerType string, crossingOfferId int64, crossingOfferAsset string) *dexOfferCrossSelf {
	return newDexOfferCrossSelf(operationIndex, offerType, crossingOfferId, crossingOfferAsset)
}

func NewSpecResolver(cs *contractSpec) *specResolver { return newSpecResolver(cs) }

func NewTimeboundFailure(failureType string, transactionMinTime, transactionMaxTime, currentLedgerTime int64, timeRemaining int64, summary, hint string) *timeboundFailure {
	return newTimeboundFailure(failureType, transactionMinTime, transactionMaxTime, currentLedgerTime, timeRemaining, summary, hint)
}

func NewTrustlineFailure(failureType string, operationIndex int, assetCode, assetIssuer, summary, hint string) *trustlineFailure {
	return newTrustlineFailure(failureType, operationIndex, assetCode, assetIssuer, summary, hint)
}

func NodeToYAML(n *Node, annotate bool) ([]byte, error) { return nodeToYAML(n, annotate) }

func NormalizeHex(s string) (string, error) { return normalizeHex(s) }

type OperationResultDiff = operationResultDiff

type OperationSpec = operationSpec

const OperationStatusFailed = operationStatusFailed

const OperationStatusMissingResult = operationStatusMissingResult

const OperationStatusNotRun = operationStatusNotRun

const OperationStatusSuccess = operationStatusSuccess

const OperationStatusUnpairedResult = operationStatusUnpairedResult

func OperationThresholdLevel(opType xdr.OperationType) string { return operationThresholdLevel(opType) }

func ParseAsset(s string) (xdr.Asset, error) { return parseAsset(s) }

func ParseContractCode(code []byte) (parsed *ContractCode, err error) { return parseContractCode(code) }

func ParseContractSpec(data []byte) (*contractSpec, error) { return parseContractSpec(data) }

func ParseScVal(input any) (xdr.ScVal, error) { return parseScVal(input) }

type PathInefficiencyDiagnosis = pathInefficiencyDiagnosis

type PredicateChange = predicateChange

func Protocol21Reasons() map[string]Reason { return protocol21Reasons() }

type ProtocolUpgradeDiagnosis = protocolUpgradeDiagnosis

const RFC5531LastFragMask = rFC5531LastFragMask

const RFC5531LengthMask = rFC5531LengthMask

func ReadAndValidateJSON(r io.Reader) ([]byte, error) { return readAndValidateJSON(r) }

const ReasonIllegalCharacter = reasonIllegalCharacter

func ReasonLookupTable() map[string]Reason { return reasonLookupTable() }

const ReasonMalformed = reasonMalformed

const ReasonPadding = reasonPadding

const ReasonTrailingBytes = reasonTrailingBytes

const ReasonTruncated = reasonTruncated

func RedactAddress(addr string) string { return redactAddress(addr) }

func RedactHashes() RedactionPolicy { return redactHashes() }

func RedactHashesAndSignatures() RedactionPolicy { return redactHashesAndSignatures() }

func RedactIdentifiers() RedactionPolicy { return redactIdentifiers() }

func RedactSignatures() RedactionPolicy { return redactSignatures() }

func RedactValue(v *Value, p RedactionPolicy) (*Value, []string, error) { return redactValue(v, p) }

const RedactedAddressMarker = redactedAddressMarker

const RedactedField = redactedField

const RedactedHash = redactedHash

const RedactedIdentifier = redactedIdentifier

const RedactedSignature = redactedSignature

func RegisterLintRule(rule LintRule) { registerLintRule(rule) }

func RegisterType(name string, ctor func() any, priority int) error {
	return registerType(name, ctor, priority)
}

func RequiredThresholdForLevel(entry *xdr.AccountEntry, level string) uint8 {
	return requiredThresholdForLevel(entry, level)
}

type ResourceFailureDiagnosis = resourceFailureDiagnosis

const ResourceFailureInsufficientFee = resourceFailureInsufficientFee

const ResourceFailureInvalidDeclaration = resourceFailureInvalidDeclaration

type ResourceFailureKind = resourceFailureKind

const ResourceFailureLimitExceeded = resourceFailureLimitExceeded

type ResourceLimits = resourceLimits

type ResourceUsageRow = resourceUsageRow

func RoundTripBase64(payload, typeName string) (*roundTripReport, error) {
	return roundTripBase64(payload, typeName)
}

const RoundTripBinary = roundTripBinary

type RoundTripCase = roundTripCase

const RoundTripJSON = roundTripJSON

func RoundTripJSONBase64(payload, typeName string) (*roundTripReport, error) {
	return roundTripJSONBase64(payload, typeName)
}

func RoundTripJSONValue(v *Value) (*roundTripReport, error) { return roundTripJSONValue(v) }

func RoundTripRegistry(route roundTripRoute) *roundTripSuiteReport { return roundTripRegistry(route) }

type RoundTripReport = roundTripReport

type RoundTripRoute = roundTripRoute

func RoundTripRouteBase64(payload, typeName string, route roundTripRoute) (*roundTripReport, error) {
	return roundTripRouteBase64(payload, typeName, route)
}

func RoundTripRouteValue(v *Value, route roundTripRoute) (*roundTripReport, error) {
	return roundTripRouteValue(v, route)
}

type RoundTripSuiteReport = roundTripSuiteReport

func RoundTripValue(v *Value) (*roundTripReport, error) { return roundTripValue(v) }

func RunRoundTripSuite(route roundTripRoute, cases []roundTripCase) *roundTripSuiteReport {
	return runRoundTripSuite(route, cases)
}

const SACKeyAdmin = sACKeyAdmin

const SACKeyAllowance = sACKeyAllowance

const SACKeyBalance = sACKeyBalance

const SACKeyState = sACKeyState

type SACStorageKey = sACStorageKey

func SemanticMemoComparison(left, right xdr.Memo) (equivalent bool, note string) {
	return semanticMemoComparison(left, right)
}

type SetTrustLineFlagsDiagnosis = setTrustLineFlagsDiagnosis

type SignatureDiagnosis = signatureDiagnosis

type SignatureSpec = signatureSpec

type SignerDrift = signerDrift

type SignerDriftDetector = signerDriftDetector

type SignerInfo = signerInfo

type SignerQuorumAnalysis = signerQuorumAnalysis

type SignerSetDiff = internalSignerSetDiff

type SimulationDiagnosis = simulationDiagnosis

type SimulationExplanation = simulationExplanation

type SimulationKind = simulationKind

const SimulationKindArchivedEntry = simulationKindArchivedEntry

const SimulationKindAuthMissing = simulationKindAuthMissing

const SimulationKindCPUExceeded = simulationKindCPUExceeded

const SimulationKindContractTrapped = simulationKindContractTrapped

const SimulationKindInsufficientFee = simulationKindInsufficientFee

const SimulationKindInvalidInput = simulationKindInvalidInput

const SimulationKindMemoryExceeded = simulationKindMemoryExceeded

const SimulationKindMissingFootprint = simulationKindMissingFootprint

const SimulationKindSuccess = simulationKindSuccess

const SimulationKindUnknown = simulationKindUnknown

type SimulationResourceUsage = simulationResourceUsage

type SimulationRestorePreamble = simulationRestorePreamble

type SimulationRestoreSummary = simulationRestoreSummary

type SorobanDataSpec = sorobanDataSpec

func SortMapKeys(m map[string]any) []string { return sortMapKeys(m) }

type SpecResolver = specResolver

func SpecTypeSignature(td xdr.ScSpecTypeDef) string { return specTypeSignature(td) }

type SponsorshipDiagnosis = sponsorshipDiagnosis

type SponsorshipStep = sponsorshipStep

const StageBase64 = stageBase64

const StageFeeBumpWrapper = stageFeeBumpWrapper

const StageNone = stageNone

const StageOperation = stageOperation

const StagePreOperation = stagePreOperation

const StageXDR = stageXDR

type StdinFraming = stdinFraming

const StdinFramingBinary = stdinFramingBinary

const StdinFramingLines = stdinFramingLines

const StdinFramingUnknown = stdinFramingUnknown

type StdinPipe = stdinPipe

type StdinPipeOption = stdinPipeOption

type StreamFraming = streamFraming

type StreamOption = streamOption

type StreamParser = streamParser

func SummarizePredicateDiff(left, right xdr.ClaimPredicate) string {
	return summarizePredicateDiff(left, right)
}

func TTLExpiryAt(referenceLedgerSeq, liveUntilLedgerSeq uint32, referenceCloseTime time.Time) (time.Time, bool) {
	return tTLExpiryAt(referenceLedgerSeq, liveUntilLedgerSeq, referenceCloseTime)
}

type ThreeWayChange = threeWayChange

const ThresholdLevelLow = thresholdLevelLow

type TimeBoundsSpec = timeBoundsSpec

type TimeboundFailure = timeboundFailure

const TransitionCreated = transitionCreated

const TransitionDeleted = transitionDeleted

const TransitionUpdated = transitionUpdated

type TrappedReason = trappedReason

type TrustlineFailure = trustlineFailure

type TxSpec = txSpec

type TypeInfo = typeInfo

const ValTypeExternRef = valTypeExternRef

const ValTypeF32 = valTypeF32

const ValTypeF64 = valTypeF64

const ValTypeFuncRef = valTypeFuncRef

const ValTypeI32 = valTypeI32

const ValTypeI64 = valTypeI64

const ValTypeV128 = valTypeV128

func ValidateAccountAddress(v any, path string) error { return validateAccountAddress(v, path) }

func ValidateChangeTrustLine(v any, path string) error { return validateChangeTrustLine(v, path) }

func ValidateClaimant(c xdr.Claimant) error { return validateClaimant(c) }

func ValidateContractAddress(v any, path string) error { return validateContractAddress(v, path) }

func ValidateLedgerBounds(lb *xdr.LedgerBounds) error { return validateLedgerBounds(lb) }

func ValidateNonNegativeAmount(v any, path string) error { return validateNonNegativeAmount(v, path) }

func ValidateNonNegativeNumber(v any, path string) error { return validateNonNegativeNumber(v, path) }

func ValidatePositiveAmount(v any, path string) error { return validatePositiveAmount(v, path) }

func ValidateValue(val any, rule *SchemaRule, path string) error {
	return validateValue(val, rule, path)
}

type ValidationError = validationError

type ValidationErrors = validationErrors

type ValidationResult = validationResult

func VerifyPreconditionExpiry(env *xdr.TransactionEnvelope, refTime time.Time) *PreconditionExpiryResult {
	return verifyPreconditionExpiry(env, refTime)
}

type WASMCustomSection = wASMCustomSection

type WASMExportKind = wASMExportKind

type WASMFunctionBody = wASMFunctionBody

type WASMFunctionType = wASMFunctionType

type WASMInstruction = wASMInstruction

type WASMModule = wASMModule

type WASMValType = wASMValType

func WithBufferSize(size int) streamOption { return withBufferSize(size) }

func WithFraming(f streamFraming) streamOption { return withFraming(f) }

func WithMaxRecordSize(maxSize uint32) streamOption { return withMaxRecordSize(maxSize) }

func WithMultiStreamComments(prefixes ...string) MultiStreamOption {
	return withMultiStreamComments(prefixes...)
}

func WithMultiStreamMaxBuffer(maxBytes int) MultiStreamOption {
	return withMultiStreamMaxBuffer(maxBytes)
}

func WithStdinPipeBuffer(n int) stdinPipeOption { return withStdinPipeBuffer(n) }

func WrapWithDiagnostics(data []byte, err error) error { return wrapWithDiagnostics(data, err) }

func WriteBase64Line(w io.Writer, record []byte) error { return writeBase64Line(w, record) }

func WriteLengthPrefixed(w io.Writer, record []byte) error { return writeLengthPrefixed(w, record) }

func WriteMultiStream(w io.Writer, values []*Value) error { return writeMultiStream(w, values) }

func WriteMultiStreamHex(w io.Writer, values []*Value) error { return writeMultiStreamHex(w, values) }

func XDRToYAML(payload string, typeName string, annotate bool) ([]byte, error) {
	return xDRToYAML(payload, typeName, annotate)
}

type YAMLDocument = yAMLDocument

func YAMLToJSON(yamlData []byte) ([]byte, error) { return yAMLToJSON(yamlData) }

func YAMLToXDR(yamlData []byte, typeName string) ([]byte, string, error) {
	return yAMLToXDR(yamlData, typeName)
}
