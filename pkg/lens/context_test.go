package lens_test

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

// cancelAfter cancels itself on the n-th Err call, i.e. part way through work.
type cancelAfter struct {
	context.Context
	cancel context.CancelFunc
	n      int
}

func (c *cancelAfter) Err() error {
	if c.n--; c.n == 0 {
		c.cancel()
	}
	return c.Context.Err()
}

func TestDetectContextCancelledMidway(t *testing.T) {
	batch := xdr.LedgerCloseMetaBatch{LedgerCloseMetas: make([]xdr.LedgerCloseMeta, 2000)}
	for i := range batch.LedgerCloseMetas {
		batch.LedgerCloseMetas[i] = xdr.LedgerCloseMeta{V0: &xdr.LedgerCloseMetaV0{}}
	}
	payload, err := xdr.MarshalBase64(batch)
	if err != nil {
		t.Fatal(err)
	}
	before := runtime.NumGoroutine()
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err = lens.DetectContext(&cancelAfter{Context: base, cancel: cancel, n: 10}, payload)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Errorf("goroutines grew from %d to %d", before, after)
	}
}

func TestDiffContextDeadline(t *testing.T) {
	list := func(offset int) *lens.Value {
		n := &lens.Node{Kind: lens.KindList, Children: make([]*lens.Node, 10_000)}
		for i := range n.Children {
			n.Children[i] = &lens.Node{Kind: lens.KindScalar, Value: int64(i + offset)}
		}
		return &lens.Value{Type: "List", Node: n}
	}
	left, right := list(0), list(1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	_, err := lens.DiffWithOptionsContext(ctx, left, right, lens.DiffOptions{AlignLists: true})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded", err)
	}
}

// Compare with BenchmarkDecodeAsBaseline to measure the cost of the checks.
func BenchmarkDecodeAsContext(b *testing.B) {
	payload := benchmarkEnvelope(b)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for b.Loop() {
		if _, err := lens.DecodeAsContext(ctx, payload, "TransactionEnvelope"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDecodeAsBaseline(b *testing.B) {
	payload := benchmarkEnvelope(b)
	for b.Loop() {
		if _, err := lens.DecodeAs(payload, "TransactionEnvelope"); err != nil {
			b.Fatal(err)
		}
	}
}

func benchmarkEnvelope(b *testing.B) string {
	b.Helper()
	payload, err := readFixture("tx_success.env")
	if err != nil {
		b.Fatal(err)
	}
	return payload
}
