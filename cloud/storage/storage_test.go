package storage

import (
	"context"
	"testing"

	ftest "pkg.krewire.com/go/devtools/testing"
)

// kvBackends returns every backend so behavior tests run against the contract.
func kvBackends(t *testing.T) map[string]KV {
	t.Helper()
	file, err := NewFile(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return map[string]KV{
		"memory": NewMemory(),
		"file":   file,
	}
}

func TestKVContract_AllBackends(t *testing.T) {
	ctx := context.Background()
	for name, kv := range kvBackends(t) {
		t.Run(name, func(t *testing.T) {
			_, ok, err := kv.Get(ctx, "missing")
			ftest.NoError(t, err)
			if ok {
				t.Error("missing key reported ok")
			}

			ftest.NoError(t, kv.Put(ctx, "a/b.txt", []byte("hello")))
			val, ok, err := kv.Get(ctx, "a/b.txt")
			ftest.NoError(t, err)
			if !ok || string(val) != "hello" {
				t.Errorf("get = %q %v", val, ok)
			}

			keys, err := kv.List(ctx, "a/")
			ftest.NoError(t, err)
			ftest.Equal(t, 1, len(keys))
			if len(keys) == 1 {
				ftest.Equal(t, "a/b.txt", keys[0])
			}

			ftest.NoError(t, kv.Put(ctx, "a/c.txt", []byte("x")))
			all, err := kv.List(ctx, "")
			ftest.NoError(t, err)
			ftest.Equal(t, 2, len(all))

			ftest.NoError(t, kv.Delete(ctx, "a/b.txt"))
			_, ok, err = kv.Get(ctx, "a/b.txt")
			ftest.NoError(t, err)
			if ok {
				t.Error("deleted key still present")
			}
			// deleting absent key is not an error
			ftest.NoError(t, kv.Delete(ctx, "a/b.txt"))

			if akv, ok := kv.(AtomicKV); ok {
				stored, err := akv.PutIfAbsent(ctx, "atomic/k", []byte("1"))
				ftest.NoError(t, err)
				if !stored {
					t.Error("expected first PutIfAbsent to succeed")
				}
				stored, err = akv.PutIfAbsent(ctx, "atomic/k", []byte("2"))
				ftest.NoError(t, err)
				if stored {
					t.Error("expected second PutIfAbsent to fail")
				}
				v, _, _ := akv.Get(ctx, "atomic/k")
				if string(v) != "1" {
					t.Errorf("expected original value 1, got %s", v)
				}
			}
		})
	}
}

func TestFileKV_RejectsTraversal(t *testing.T) {
	kv, err := NewFile(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = kv.Put(context.Background(), "../escape.txt", []byte("x"))
	if err == nil {
		t.Fatal("expected traversal rejection")
	}
}
