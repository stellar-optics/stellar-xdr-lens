package lens

import (
	"context"
	"fmt"
	"reflect"
	"strings"
)

// DecodeSelected decodes payload and returns the subtree at path. The result
// is what Decode, or DecodeAs when typeName is set, followed by Node.QueryPath
// would give, but branches outside the path are not built. Raw still holds the
// whole decoded value.
//
// When typeName is empty and the payload matches several types, ranking them
// can need their node counts. The candidate trees are then built in full.
//
// The error matches ErrNodeNotFound when the payload decodes but has nothing
// at path.
func DecodeSelected(payload, typeName, path string) (*Value, error) {
	return DecodeSelectedContext(context.Background(), payload, typeName, path)
}

// DecodeSelectedContext is DecodeSelected bounded by ctx and honouring any
// EnrichOptions attached to ctx.
func DecodeSelectedContext(ctx context.Context, payload, typeName, path string) (*Value, error) {
	opts := EnrichOptionsFromContext(ctx)
	if typeName == "" {
		best, err := detectBest(ctx, payload)
		if err != nil {
			return nil, err
		}
		if best.value == nil {
			return selectDecoded(ctx, opts, best.t, best.dest, path)
		}
		node := best.value.Node.QueryPath(path)
		if node == nil {
			return nil, fmt.Errorf("%w: %q", ErrNodeNotFound, path)
		}
		return &Value{Type: best.value.Type, Node: node, Raw: best.value.Raw}, nil
	}

	if err := interrupted(ctx, "decode"); err != nil {
		return nil, err
	}
	payload = normalizeInput(payload)
	if payload == "" {
		return nil, ErrEmptyInput
	}
	raw, err := decodeBase64(payload)
	if err != nil {
		return nil, err
	}
	for _, t := range registryEntries() {
		if strings.EqualFold(t.name, typeName) {
			dest := t.new()
			if err := unmarshalXDR(raw, dest, t.name); err != nil {
				return nil, err
			}
			return selectDecoded(ctx, opts, t, dest, path)
		}
	}
	return nil, fmt.Errorf("%w: %q (see `lens types` for the supported list)", ErrUnknownType, typeName)
}

// selectDecoded builds only the part of dest's tree that path selects.
func selectDecoded(ctx context.Context, opts EnrichOptions, t xdrType, dest any, path string) (*Value, error) {
	b := treeBuilder{c: newCanceller(ctx), opts: opts, deferred: map[*Node]deferredChildren{}}
	root := b.build("", reflect.ValueOf(dest).Elem(), 0)
	if err := interrupted(ctx, "decode"); err != nil {
		return nil, err
	}
	if root == nil {
		return nil, fmt.Errorf("%w: %s produced an empty tree", ErrInvalidXDR, t.name)
	}
	root.TypeName = t.name
	node := queryPath(root, path, b.expand)
	if node == nil {
		return nil, fmt.Errorf("%w: %q", ErrNodeNotFound, path)
	}
	b.complete(node)
	if err := interrupted(ctx, "decode"); err != nil {
		return nil, err
	}
	return &Value{Type: t.name, Node: node, Raw: dest}, nil
}
