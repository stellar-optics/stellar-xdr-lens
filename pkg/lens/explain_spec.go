package lens

import (
	"fmt"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// ExplainContractError formats contract error explanation using a loaded spec.
func ExplainContractError(entries []xdr.ScSpecEntry, errorCode uint32) string {
	errSpec, ok := LookupContractError(entries, errorCode)
	if !ok {
		return fmt.Sprintf("Result: FAILED — Error(Contract, #%d)", errorCode)
	}
	var b stringsBuilder
	b.WriteString(fmt.Sprintf("Result: FAILED — Error(Contract, #%d)\n", errorCode))
	b.WriteString(fmt.Sprintf("  Error: %s (from contract spec)\n", errSpec.Name))
	if errSpec.Doc != "" {
		b.WriteString(fmt.Sprintf("    \"%s\"\n", errSpec.Doc))
	}
	return b.String()
}

type stringsBuilder struct {
	buf []byte
}

func (sb *stringsBuilder) WriteString(s string) {
	sb.buf = append(sb.buf, s...)
}

func (sb *stringsBuilder) String() string {
	return string(sb.buf)
}
