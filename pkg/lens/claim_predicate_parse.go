package lens

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// maxClaimPredicateParseDepth bounds recursion so deeply nested expressions
// fail with an error instead of exhausting the stack.
const maxClaimPredicateParseDepth = 64

// ParseClaimPredicate parses a boolean claim predicate expression into an
// xdr.ClaimPredicate. Both infix and function forms are accepted:
//
//	UNCONDITIONAL
//	BEFORE_ABS(unix_timestamp)
//	BEFORE_REL(seconds)
//	NOT(predicate)  or  NOT predicate
//	AND(left, right)  or  left AND right
//	OR(left, right)   or  left OR right
//
// Operator names are case-insensitive and whitespace around tokens is ignored.
// AND and OR accept exactly two predicates, matching the protocol limit.
func ParseClaimPredicate(expr string) (xdr.ClaimPredicate, error) {
	p := &claimPredicateParser{input: expr}
	out, err := p.parseOr(0)
	if err == nil {
		p.skipSpace()
		if p.pos < len(p.input) {
			err = fmt.Errorf("%w: unexpected trailing input %q in claim predicate",
				ErrInvalidArgument, p.input[p.pos:])
		}
	}
	if err != nil {
		// Keep ErrUnsupportedType in the chain so callers that classify a
		// lossy predicate rendering as unsupported still recognize it.
		return xdr.ClaimPredicate{}, fmt.Errorf("%w: %w", ErrUnsupportedType, err)
	}
	return out, nil
}

type claimPredicateParser struct {
	input string
	pos   int
}

func (p *claimPredicateParser) skipSpace() {
	for p.pos < len(p.input) {
		switch p.input[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

// peekWord returns the next identifier token without consuming it.
func (p *claimPredicateParser) peekWord() string {
	p.skipSpace()
	start := p.pos
	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			p.pos++
			continue
		}
		break
	}
	word := p.input[start:p.pos]
	p.pos = start
	return word
}

func (p *claimPredicateParser) consumeWord() string {
	word := p.peekWord()
	p.pos += len(word)
	p.skipSpace()
	return word
}

func (p *claimPredicateParser) peekByte() byte {
	p.skipSpace()
	if p.pos >= len(p.input) {
		return 0
	}
	return p.input[p.pos]
}

func (p *claimPredicateParser) consumeByte(want byte) bool {
	p.skipSpace()
	if p.pos < len(p.input) && p.input[p.pos] == want {
		p.pos++
		return true
	}
	return false
}

func (p *claimPredicateParser) expectByte(want byte) error {
	if !p.consumeByte(want) {
		return fmt.Errorf("%w: expected %q in claim predicate expression", ErrInvalidArgument, want)
	}
	return nil
}

func (p *claimPredicateParser) parseOr(depth int) (xdr.ClaimPredicate, error) {
	if depth > maxClaimPredicateParseDepth {
		return xdr.ClaimPredicate{}, fmt.Errorf("%w: claim predicate expression exceeds maximum depth %d",
			ErrInvalidArgument, maxClaimPredicateParseDepth)
	}
	left, err := p.parseAnd(depth)
	if err != nil {
		return xdr.ClaimPredicate{}, err
	}
	for {
		saved := p.pos
		word := p.consumeWord()
		if !strings.EqualFold(word, "OR") {
			p.pos = saved
			return left, nil
		}
		right, err := p.parseAnd(depth + 1)
		if err != nil {
			return xdr.ClaimPredicate{}, err
		}
		children := []xdr.ClaimPredicate{left, right}
		left = xdr.ClaimPredicate{
			Type:         xdr.ClaimPredicateTypeClaimPredicateOr,
			OrPredicates: &children,
		}
	}
}

func (p *claimPredicateParser) parseAnd(depth int) (xdr.ClaimPredicate, error) {
	left, err := p.parseUnary(depth)
	if err != nil {
		return xdr.ClaimPredicate{}, err
	}
	for {
		saved := p.pos
		word := p.consumeWord()
		if !strings.EqualFold(word, "AND") {
			p.pos = saved
			return left, nil
		}
		right, err := p.parseUnary(depth + 1)
		if err != nil {
			return xdr.ClaimPredicate{}, err
		}
		children := []xdr.ClaimPredicate{left, right}
		left = xdr.ClaimPredicate{
			Type:          xdr.ClaimPredicateTypeClaimPredicateAnd,
			AndPredicates: &children,
		}
	}
}

func (p *claimPredicateParser) parseUnary(depth int) (xdr.ClaimPredicate, error) {
	if depth > maxClaimPredicateParseDepth {
		return xdr.ClaimPredicate{}, fmt.Errorf("%w: claim predicate expression exceeds maximum depth %d",
			ErrInvalidArgument, maxClaimPredicateParseDepth)
	}
	saved := p.pos
	if strings.EqualFold(p.peekWord(), "NOT") {
		p.consumeWord()
		if p.peekByte() == '(' {
			// NOT(expression)
			p.pos++
			child, err := p.parseOr(depth + 1)
			if err != nil {
				return xdr.ClaimPredicate{}, err
			}
			if err := p.expectByte(')'); err != nil {
				return xdr.ClaimPredicate{}, err
			}
			ptr := &child
			return xdr.ClaimPredicate{
				Type:         xdr.ClaimPredicateTypeClaimPredicateNot,
				NotPredicate: &ptr,
			}, nil
		}
		child, err := p.parseUnary(depth + 1)
		if err != nil {
			return xdr.ClaimPredicate{}, err
		}
		ptr := &child
		return xdr.ClaimPredicate{
			Type:         xdr.ClaimPredicateTypeClaimPredicateNot,
			NotPredicate: &ptr,
		}, nil
	}
	p.pos = saved
	return p.parsePrimary(depth)
}

func (p *claimPredicateParser) parsePrimary(depth int) (xdr.ClaimPredicate, error) {
	if p.consumeByte('(') {
		child, err := p.parseOr(depth + 1)
		if err != nil {
			return xdr.ClaimPredicate{}, err
		}
		if err := p.expectByte(')'); err != nil {
			return xdr.ClaimPredicate{}, err
		}
		return child, nil
	}

	word := p.consumeWord()
	if word == "" {
		return xdr.ClaimPredicate{}, fmt.Errorf("%w: expected a claim predicate at position %d", ErrInvalidArgument, p.pos)
	}
	op := strings.ToUpper(word)
	if op == "UNCONDITIONAL" {
		return xdr.ClaimPredicate{Type: xdr.ClaimPredicateTypeClaimPredicateUnconditional}, nil
	}

	if err := p.expectByte('('); err != nil {
		return xdr.ClaimPredicate{}, err
	}
	switch op {
	case "BEFORE_ABS", "BEFORE_REL":
		start := p.pos
		p.skipSpace()
		if p.pos < len(p.input) && (p.input[p.pos] == '-' || p.input[p.pos] == '+') {
			p.pos++
		}
		for p.pos < len(p.input) && p.input[p.pos] >= '0' && p.input[p.pos] <= '9' {
			p.pos++
		}
		token := strings.TrimSpace(p.input[start:p.pos])
		if err := p.expectByte(')'); err != nil {
			return xdr.ClaimPredicate{}, err
		}
		value, err := strconv.ParseInt(token, 10, 64)
		if err != nil {
			return xdr.ClaimPredicate{}, fmt.Errorf("%w: %s argument %q is not an integer",
				ErrInvalidArgument, op, token)
		}
		v := xdr.Int64(value)
		if op == "BEFORE_ABS" {
			return xdr.ClaimPredicate{
				Type:      xdr.ClaimPredicateTypeClaimPredicateBeforeAbsoluteTime,
				AbsBefore: &v,
			}, nil
		}
		return xdr.ClaimPredicate{
			Type:      xdr.ClaimPredicateTypeClaimPredicateBeforeRelativeTime,
			RelBefore: &v,
		}, nil

	case "NOT":
		child, err := p.parseOr(depth + 1)
		if err != nil {
			return xdr.ClaimPredicate{}, err
		}
		if err := p.expectByte(')'); err != nil {
			return xdr.ClaimPredicate{}, err
		}
		ptr := &child
		return xdr.ClaimPredicate{
			Type:         xdr.ClaimPredicateTypeClaimPredicateNot,
			NotPredicate: &ptr,
		}, nil

	case "AND", "OR":
		left, err := p.parseOr(depth + 1)
		if err != nil {
			return xdr.ClaimPredicate{}, err
		}
		if err := p.expectByte(','); err != nil {
			return xdr.ClaimPredicate{}, err
		}
		right, err := p.parseOr(depth + 1)
		if err != nil {
			return xdr.ClaimPredicate{}, err
		}
		if err := p.expectByte(')'); err != nil {
			return xdr.ClaimPredicate{}, err
		}
		children := []xdr.ClaimPredicate{left, right}
		if op == "AND" {
			return xdr.ClaimPredicate{
				Type:          xdr.ClaimPredicateTypeClaimPredicateAnd,
				AndPredicates: &children,
			}, nil
		}
		return xdr.ClaimPredicate{
			Type:         xdr.ClaimPredicateTypeClaimPredicateOr,
			OrPredicates: &children,
		}, nil

	default:
		return xdr.ClaimPredicate{}, fmt.Errorf("%w: unknown claim predicate operator %q", ErrInvalidArgument, op)
	}
}
