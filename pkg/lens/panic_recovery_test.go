package lens

import (
	"reflect"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"
)

type fatalRuntimeError string

func (e fatalRuntimeError) Error() string { return string(e) }
func (e fatalRuntimeError) RuntimeError() {}

type panicTestValue struct{}

func TestEnrichRethrowsFatalRuntimePanics(t *testing.T) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			t.Fatal("expected fatal runtime panic to propagate")
		}
		if _, ok := recovered.(runtimeError); !ok {
			// Accept either the custom error or an internal wrapper; the key
			// requirement is that it is not swallowed.
			if got, ok := recovered.(fatalRuntimeError); !ok || string(got) != "out of memory" {
				t.Fatalf("unexpected recovered panic: %v", recovered)
			}
		}
	}()

	typ := reflect.TypeOf(panicTestValue{})
	registerEnricher(typ, func(reflect.Value) (string, any, bool) {
		panic(fatalRuntimeError("out of memory"))
	})
	defer delete(enricherFor, typ)

	enrich(reflect.ValueOf(panicTestValue{}))
	t.Fatal("enrich swallowed a fatal runtime panic")
}

type runtimeError = interface {
	Error() string
	RuntimeError()
}

func TestEnrichRecoversOrdinaryPanics(t *testing.T) {
	typ := reflect.TypeOf(panicTestValue{})
	registerEnricher(typ, func(reflect.Value) (string, any, bool) {
		panic("malformed union arm")
	})
	defer delete(enricherFor, typ)

	display, raw, ok := enrich(reflect.ValueOf(panicTestValue{}))
	if ok || display != "" || raw != nil {
		t.Fatalf("enrich() = (%q, %v, %v), want zero values and ok=false", display, raw, ok)
	}
}

func TestIsFatalRuntimePanic(t *testing.T) {
	cases := []struct {
		value any
		want  bool
	}{
		{fatalRuntimeError("runtime: out of memory"), true},
		{fatalRuntimeError("runtime: goroutine stack exceeds 1000000000-byte limit: stack overflow"), true},
		{fatalRuntimeError("some other runtime error"), false},
		{"out of memory", false},
		{xdr.Uint32(1), false},
	}
	for _, tc := range cases {
		if got := isFatalRuntimePanic(tc.value); got != tc.want {
			t.Errorf("isFatalRuntimePanic(%v) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestNodeHookRethrowsFatalRuntimePanic(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected fatal runtime panic from node hook to propagate")
		}
	}()

	typ := reflect.TypeOf(panicTestValue{})
	nodeHooks[typ] = func(*Node, any) { panic(fatalRuntimeError("stack overflow")) }
	defer delete(nodeHooks, typ)

	runNodeHook(&Node{}, reflect.ValueOf(panicTestValue{}))
	t.Fatal("runNodeHook swallowed a fatal runtime panic")
}
