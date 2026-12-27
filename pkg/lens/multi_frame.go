package lens

import (
	"bytes"
	"fmt"

	"github.com/stellar/go-stellar-sdk/xdr"
)

// DecodeMulti decodes a raw byte stream that contains one or more concatenated
// XDR values of the named type. It returns every value in stream order.
//
// The type name is required because raw XDR has no framing: the decoder needs
// the type to know where one value ends and the next begins. Use an empty
// typeName only with line-based payloads through DecodeMultiStream instead.
func DecodeMulti(payload string, typeName string) ([]*Value, error) {
	if len(payload) == 0 {
		return nil, ErrEmptyInput
	}
	if typeName == "" {
		return nil, fmt.Errorf("%w: DecodeMulti requires a type name to find frame boundaries", ErrInvalidArgument)
	}
	t, ok := registryType(typeName)
	if !ok {
		return nil, fmt.Errorf("%w: %q (see `lens types` for the supported list)", ErrUnknownType, typeName)
	}

	reader := bytes.NewReader([]byte(payload))
	var values []*Value
	for frame := 0; reader.Len() > 0; frame++ {
		dest := t.new()
		n, err := xdr.Unmarshal(reader, dest)
		if err != nil {
			return nil, fmt.Errorf("%w: frame %d at offset %d: %w",
				ErrInvalidXDR, frame, int64(len(payload))-int64(reader.Len()), err)
		}
		if n <= 0 {
			return nil, fmt.Errorf("%w: frame %d consumed no bytes", ErrInvalidXDR, frame)
		}
		v, err := valueFromDecoded(t, dest)
		if err != nil {
			return nil, err
		}
		values = append(values, v)
	}
	if len(values) == 0 {
		return nil, ErrEmptyInput
	}
	return values, nil
}
