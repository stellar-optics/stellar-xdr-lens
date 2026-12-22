package lens

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// SCPExplanation is the human-readable interpretation of an SCP statement,
// nomination or ballot.
type SCPExplanation struct {
	// Type is "SCPStatement", "SCPNomination" or "SCPBallot".
	Type string `json:"type"`
	// NodeID is the statement author's strkey address, when present.
	NodeID string `json:"nodeId,omitempty"`
	// NodeIndex and NodeCount give the author's position in the supplied
	// quorum set, one-based when known.
	NodeIndex int `json:"nodeIndex,omitempty"`
	NodeCount int `json:"nodeCount,omitempty"`
	// Phase is the statement phase name (prepare, confirm, externalize,
	// nominate).
	Phase string `json:"phase,omitempty"`
	// Slot is the ledger slot the message is about.
	Slot uint64 `json:"slot,omitempty"`
	// BallotCounter and BallotHash describe the primary ballot.
	BallotCounter uint32 `json:"ballotCounter,omitempty"`
	BallotHash    string `json:"ballotHash,omitempty"`
	// QuorumSetHash is the hash of the quorum set the author used.
	QuorumSetHash string `json:"quorumSetHash,omitempty"`
	// QuorumSet describes the quorum set when supplied.
	QuorumSet *SCPQuorumSetExplanation `json:"quorumSet,omitempty"`
	// Votes and Accepted list nominated value hashes.
	Votes    []string `json:"votes,omitempty"`
	Accepted []string `json:"accepted,omitempty"`
	// Prepared, PreparedPrime, and counter fields add protocol context.
	Prepared      *SCPBallotExplanation `json:"prepared,omitempty"`
	PreparedPrime *SCPBallotExplanation `json:"preparedPrime,omitempty"`
	NPrepared     uint32                `json:"nPrepared,omitempty"`
	NCommit       uint32                `json:"nCommit,omitempty"`
	NC            uint32                `json:"nC,omitempty"`
	NH            uint32                `json:"nH,omitempty"`
	// Interpretation is a plain-English sentence about the message.
	Interpretation string `json:"interpretation,omitempty"`
}

// SCPBallotExplanation describes one ballot.
type SCPBallotExplanation struct {
	Counter uint32 `json:"counter"`
	Value   string `json:"value"`
}

// SCPQuorumSetExplanation describes a quorum set supplied as context.
type SCPQuorumSetExplanation struct {
	Threshold  uint32   `json:"threshold"`
	Validators []string `json:"validators,omitempty"`
	InnerSets  int      `json:"innerSets,omitempty"`
}

// ExplainSCPStatement interprets an SCP statement without external quorum
// context. The quorum set hash is reported, but the threshold and validator
// list cannot be recovered from the statement alone.
func ExplainSCPStatement(stmt *xdr.ScpStatement) (*SCPExplanation, error) {
	return ExplainSCPStatementWithQuorum(stmt, nil)
}

// ExplainSCPStatementWithQuorum interprets an SCP statement with an optional
// quorum set, which adds the threshold, validator list and the author's
// position within the set.
func ExplainSCPStatementWithQuorum(stmt *xdr.ScpStatement, qs *xdr.ScpQuorumSet) (*SCPExplanation, error) {
	if stmt == nil {
		return nil, fmt.Errorf("%w: nil ScpStatement", ErrInvalidArgument)
	}
	e := &SCPExplanation{
		Type: "SCPStatement",
		Slot: uint64(stmt.SlotIndex),
	}
	if addr, err := stmt.NodeId.GetAddress(); err == nil {
		e.NodeID = addr
	}
	if qs != nil {
		e.QuorumSet = summarizeSCPQuorumSet(qs)
		validators := flattenSCPValidators(*qs)
		e.NodeCount = len(validators)
		for i, id := range validators {
			if id == e.NodeID {
				e.NodeIndex = i + 1
				break
			}
		}
	}

	switch stmt.Pledges.Type {
	case xdr.ScpStatementTypeScpStPrepare:
		e.Phase = "prepare"
		if p := stmt.Pledges.Prepare; p != nil {
			e.QuorumSetHash = hex.EncodeToString(p.QuorumSetHash[:])
			e.BallotCounter = uint32(p.Ballot.Counter)
			e.BallotHash = hex.EncodeToString(p.Ballot.Value)
			if p.Prepared != nil {
				e.Prepared = summarizeSCPBallot(*p.Prepared)
			}
			if p.PreparedPrime != nil {
				e.PreparedPrime = summarizeSCPBallot(*p.PreparedPrime)
			}
			e.NC = uint32(p.NC)
			e.NH = uint32(p.NH)
		}
		e.Interpretation = fmt.Sprintf(
			"This node is preparing ballot (%d, %s) for ledger %d%s.",
			e.BallotCounter, shortHash(e.BallotHash), e.Slot, scpCounterMeaning(e.BallotCounter))
	case xdr.ScpStatementTypeScpStConfirm:
		e.Phase = "confirm"
		if c := stmt.Pledges.Confirm; c != nil {
			e.QuorumSetHash = hex.EncodeToString(c.QuorumSetHash[:])
			e.BallotCounter = uint32(c.Ballot.Counter)
			e.BallotHash = hex.EncodeToString(c.Ballot.Value)
			e.NPrepared = uint32(c.NPrepared)
			e.NCommit = uint32(c.NCommit)
			e.NH = uint32(c.NH)
		}
		e.Interpretation = fmt.Sprintf(
			"This node is voting to confirm ballot (%d, %s) for ledger %d%s.",
			e.BallotCounter, shortHash(e.BallotHash), e.Slot, scpCounterMeaning(e.BallotCounter))
	case xdr.ScpStatementTypeScpStExternalize:
		e.Phase = "externalize"
		if ext := stmt.Pledges.Externalize; ext != nil {
			e.QuorumSetHash = hex.EncodeToString(ext.CommitQuorumSetHash[:])
			e.BallotCounter = uint32(ext.Commit.Counter)
			e.BallotHash = hex.EncodeToString(ext.Commit.Value)
			e.NH = uint32(ext.NH)
		}
		e.Interpretation = fmt.Sprintf(
			"This node is voting to externalize ledger %d with the transaction set whose hash starts with %s. Counter %d means %s.",
			e.Slot, shortSCPHash(e.BallotHash), e.BallotCounter, scpCounterMeaning(e.BallotCounter))
	case xdr.ScpStatementTypeScpStNominate:
		e.Phase = "nominate"
		if n := stmt.Pledges.Nominate; n != nil {
			e.QuorumSetHash = hex.EncodeToString(n.QuorumSetHash[:])
			for _, v := range n.Votes {
				e.Votes = append(e.Votes, hex.EncodeToString(v))
			}
			for _, v := range n.Accepted {
				e.Accepted = append(e.Accepted, hex.EncodeToString(v))
			}
		}
		e.Interpretation = fmt.Sprintf(
			"This node is nominating %d value(s) and accepting %d value(s) for ledger %d.",
			len(e.Votes), len(e.Accepted), e.Slot)
	default:
		e.Phase = "unknown"
		e.Interpretation = fmt.Sprintf("This node is making an unknown SCP statement for ledger %d.", e.Slot)
	}
	return e, nil
}

// ExplainSCPNomination interprets a standalone SCP nomination message.
func ExplainSCPNomination(nom *xdr.ScpNomination) (*SCPExplanation, error) {
	if nom == nil {
		return nil, fmt.Errorf("%w: nil ScpNomination", ErrInvalidArgument)
	}
	e := &SCPExplanation{
		Type:          "SCPNomination",
		Phase:         "nominate",
		QuorumSetHash: hex.EncodeToString(nom.QuorumSetHash[:]),
	}
	for _, v := range nom.Votes {
		e.Votes = append(e.Votes, hex.EncodeToString(v))
	}
	for _, v := range nom.Accepted {
		e.Accepted = append(e.Accepted, hex.EncodeToString(v))
	}
	e.Interpretation = fmt.Sprintf(
		"This nomination proposes %d value(s) and accepts %d value(s) for the slot.",
		len(e.Votes), len(e.Accepted))
	return e, nil
}

// ExplainSCPBallot interprets a standalone SCP ballot.
func ExplainSCPBallot(ballot *xdr.ScpBallot) (*SCPExplanation, error) {
	if ballot == nil {
		return nil, fmt.Errorf("%w: nil ScpBallot", ErrInvalidArgument)
	}
	e := &SCPExplanation{
		Type:          "SCPBallot",
		BallotCounter: uint32(ballot.Counter),
		BallotHash:    hex.EncodeToString(ballot.Value),
	}
	e.Interpretation = fmt.Sprintf(
		"Ballot (%d, %s): counter %d means %s.",
		e.BallotCounter, shortSCPHash(e.BallotHash), e.BallotCounter, scpCounterMeaning(e.BallotCounter))
	return e, nil
}

func summarizeSCPBallot(b xdr.ScpBallot) *SCPBallotExplanation {
	return &SCPBallotExplanation{
		Counter: uint32(b.Counter),
		Value:   hex.EncodeToString(b.Value),
	}
}

func summarizeSCPQuorumSet(qs *xdr.ScpQuorumSet) *SCPQuorumSetExplanation {
	if qs == nil {
		return nil
	}
	out := &SCPQuorumSetExplanation{
		Threshold: uint32(qs.Threshold),
		InnerSets: len(qs.InnerSets),
	}
	for _, v := range qs.Validators {
		out.Validators = append(out.Validators, nodeIDString(v))
	}
	return out
}

func nodeIDString(v xdr.NodeId) string {
	if addr, err := v.GetAddress(); err == nil && addr != "" {
		return addr
	}
	if v.Type == xdr.PublicKeyTypePublicKeyTypeEd25519 && v.Ed25519 != nil {
		return hex.EncodeToString(v.Ed25519[:])
	}
	return "<unknown>"
}

func flattenSCPValidators(qs xdr.ScpQuorumSet) []string {
	var out []string
	for _, v := range qs.Validators {
		out = append(out, nodeIDString(v))
	}
	for _, inner := range qs.InnerSets {
		out = append(out, flattenSCPValidators(inner)...)
	}
	return out
}

func shortSCPNode(id string) string {
	if len(id) > 4 {
		return id[:4] + "..."
	}
	return id
}

func shortSCPHash(h string) string {
	if len(h) > 12 {
		return h[:12] + "..."
	}
	return h
}

func scpCounterMeaning(counter uint32) string {
	switch counter {
	case 0:
		return "this is the initial ballot attempt for this slot"
	case 1:
		return "this is the first ballot attempt for this slot"
	default:
		return fmt.Sprintf("this is ballot attempt %d for this slot", counter)
	}
}

// Headline is the single-line title of the explanation.
func (e *SCPExplanation) Headline() string {
	if e == nil {
		return "SCP"
	}
	switch e.Type {
	case "SCPNomination":
		return "SCP Nomination"
	case "SCPBallot":
		return "SCP Ballot"
	}
	h := "SCP Statement"
	if e.NodeID != "" {
		h += " from " + shortSCPNode(e.NodeID)
	}
	if e.NodeIndex > 0 && e.NodeCount > 0 {
		h += fmt.Sprintf(" (node %d of %d)", e.NodeIndex, e.NodeCount)
	}
	return h
}

// String renders the explanation in a readable consensus-debugging form.
func (e *SCPExplanation) String() string {
	if e == nil {
		return ""
	}
	switch e.Type {
	case "SCPNomination":
		var b strings.Builder
		b.WriteString("SCP Nomination:\n")
		b.WriteString("  Quorum Set Hash: " + shortSCPHash(e.QuorumSetHash) + "\n")
		fmt.Fprintf(&b, "  Votes (%d):\n", len(e.Votes))
		writeHashBullets(&b, e.Votes)
		fmt.Fprintf(&b, "  Accepted (%d):\n", len(e.Accepted))
		writeHashBullets(&b, e.Accepted)
		fmt.Fprintf(&b, "\n  Interpretation: %s\n", e.Interpretation)
		return b.String()
	case "SCPBallot":
		var b strings.Builder
		b.WriteString("SCP Ballot:\n")
		fmt.Fprintf(&b, "  Counter: %d\n", e.BallotCounter)
		fmt.Fprintf(&b, "  Value: %s\n", shortSCPHash(e.BallotHash))
		fmt.Fprintf(&b, "\n  Interpretation: %s\n", e.Interpretation)
		return b.String()
	}

	var b strings.Builder
	header := "SCP Statement"
	if e.NodeID != "" {
		header += " from " + shortSCPNode(e.NodeID)
	}
	if e.NodeIndex > 0 && e.NodeCount > 0 {
		header += fmt.Sprintf(" (node %d of %d)", e.NodeIndex, e.NodeCount)
	}
	b.WriteString(header + ":\n")
	fmt.Fprintf(&b, "  Phase: %s\n", scpPhaseLabel(e.Phase))
	fmt.Fprintf(&b, "  Slot: %d\n", e.Slot)
	if e.Phase == "nominate" {
		fmt.Fprintf(&b, "  Votes (%d):\n", len(e.Votes))
		writeHashBullets(&b, e.Votes)
		fmt.Fprintf(&b, "  Accepted (%d):\n", len(e.Accepted))
		writeHashBullets(&b, e.Accepted)
	} else {
		fmt.Fprintf(&b, "  Ballot: (%d, %s)\n", e.BallotCounter, shortSCPHash(e.BallotHash))
		if e.Prepared != nil {
			fmt.Fprintf(&b, "  Prepared: (%d, %s)\n", e.Prepared.Counter, shortSCPHash(e.Prepared.Value))
		}
		if e.PreparedPrime != nil {
			fmt.Fprintf(&b, "  Prepared': (%d, %s)\n", e.PreparedPrime.Counter, shortSCPHash(e.PreparedPrime.Value))
		}
	}
	if e.QuorumSet != nil {
		vals := make([]string, 0, len(e.QuorumSet.Validators))
		for _, v := range e.QuorumSet.Validators {
			vals = append(vals, shortSCPNode(v))
		}
		fmt.Fprintf(&b, "  Quorum Set: threshold %d of [%s]\n", e.QuorumSet.Threshold, strings.Join(vals, ", "))
	} else if e.QuorumSetHash != "" {
		fmt.Fprintf(&b, "  Quorum Set: hash %s (quorum set not supplied)\n", shortSCPHash(e.QuorumSetHash))
	}
	if e.Interpretation != "" {
		fmt.Fprintf(&b, "\n  Interpretation: %s\n", e.Interpretation)
	}
	return b.String()
}

func scpPhaseLabel(phase string) string {
	switch phase {
	case "prepare":
		return "PREPARE"
	case "confirm":
		return "CONFIRM"
	case "externalize":
		return "BALLOT (externalize)"
	case "nominate":
		return "NOMINATE"
	default:
		return strings.ToUpper(phase)
	}
}

func writeHashBullets(b *strings.Builder, hashes []string) {
	for _, h := range hashes {
		fmt.Fprintf(b, "    - %s\n", shortSCPHash(h))
	}
}
