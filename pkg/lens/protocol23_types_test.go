package lens_test

import (
	"testing"

	"github.com/stellar-optics/stellar-xdr-lens/pkg/lens"
)

func TestProtocol23TypesRegistered(t *testing.T) {
	t.Parallel()

	want := map[string]string{
		"TransactionMetaV4":        lens.CategoryTransaction,
		"OperationMetaV2":          lens.CategoryTransaction,
		"SorobanTransactionMetaV2": lens.CategorySoroban,
		"TransactionEvent":         lens.CategoryTransaction,
		"ParallelTxsComponent":     lens.CategoryTransaction,
	}

	index := map[string]lens.TypeInfo{}
	for _, info := range lens.RegistryIndex() {
		index[info.Name] = info
	}
	for name, category := range want {
		info, ok := index[name]
		if !ok {
			t.Errorf("%s is missing from RegistryIndex", name)
			continue
		}
		if info.Category != category {
			t.Errorf("%s category = %q, want %q", name, info.Category, category)
		}
		if info.Priority <= 0 || info.Description == "" {
			t.Errorf("%s has incomplete metadata: %+v", name, info)
		}
	}
}

func TestDecodeProtocol23Types(t *testing.T) {
	t.Parallel()

	cases := []struct {
		fixture  string
		typeName string
	}{
		{"transaction_meta_v4", "TransactionMetaV4"},
		{"operation_meta_v2", "OperationMetaV2"},
		{"soroban_transaction_meta_v2", "SorobanTransactionMetaV2"},
		{"transaction_event", "TransactionEvent"},
		{"parallel_txs_component", "ParallelTxsComponent"},
	}

	for _, tc := range cases {
		t.Run(tc.typeName, func(t *testing.T) {
			t.Parallel()

			v, err := lens.DecodeAs(loadFixture(t, tc.fixture), tc.typeName)
			if err != nil {
				t.Fatalf("DecodeAs(%s) error = %v", tc.typeName, err)
			}
			if v.Type != tc.typeName {
				t.Errorf("Type = %q, want %q", v.Type, tc.typeName)
			}
			if v.Node == nil {
				t.Error("decoded node tree is nil")
			}
		})
	}
}

func TestDetectUnambiguousProtocol23Types(t *testing.T) {
	t.Parallel()

	cases := []struct {
		fixture  string
		typeName string
	}{
		{"transaction_meta_v4", "TransactionMetaV4"},
		{"operation_meta_v2", "OperationMetaV2"},
		{"parallel_txs_component", "ParallelTxsComponent"},
	}

	for _, tc := range cases {
		t.Run(tc.typeName, func(t *testing.T) {
			t.Parallel()

			v, err := lens.Decode(loadFixture(t, tc.fixture))
			if err != nil {
				t.Fatalf("Decode(%s) error = %v", tc.typeName, err)
			}
			if v.Type != tc.typeName {
				t.Errorf("detected type = %q, want %q", v.Type, tc.typeName)
			}
		})
	}
}
