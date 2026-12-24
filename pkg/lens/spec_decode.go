package lens

import (
	"github.com/stellar/go-stellar-sdk/xdr"
)

// ContractSpecError represents a decoded error from a contract spec ScSpecUdtErrorEnumV0.
type ContractSpecError struct {
	Code        uint32
	Name        string
	Doc         string
	EnumName    string
}

// LookupContractError searches the contract spec entries for an ScSpecUdtErrorEnumV0
// matching the given error code N.
func LookupContractError(entries []xdr.ScSpecEntry, code uint32) (*ContractSpecError, bool) {
	for _, entry := range entries {
		if entry.Kind == xdr.ScSpecEntryKindScSpecEntryUdtErrorEnumV0 && entry.UdtErrorEnumV0 != nil {
			for _, c := range entry.UdtErrorEnumV0.Cases {
				if uint32(c.Value) == code {
					return &ContractSpecError{
						Code:     code,
						Name:     c.Name,
						Doc:      stringsTrimDoc(c.Doc),
						EnumName: entry.UdtErrorEnumV0.Name,
					}, true
				}
			}
		}
	}
	return nil, false
}

func stringsTrimDoc(s string) string {
	return s
}
