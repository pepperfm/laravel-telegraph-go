package telegraph

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/storage"
)

type storageFixture struct {
	ctx    context.Context
	client *laraveltest.Client
	cache  *cache.Cache
	memory *cache.MemoryStore
	disk   *storage.Disk
}

func newStorageFixture(t *testing.T) storageFixture {
	t.Helper()
	cfg := laraveltest.Config()
	cfg.App.BasePath = t.TempDir()
	cfg.Database.URL = ""
	client := laraveltest.New(t, laravel.Options{Config: cfg, Env: config.NewEnv(nil)}).Freeze()
	ctx := client.Context()
	memory := cache.NewMemoryStore()
	disk, err := storage.Build(ctx, config.LocalDisk{Root: t.TempDir()})
	if err != nil {
		t.Fatal("temporary disk init", err)
	}
	return storageFixture{ctx: ctx, client: client, memory: memory, cache: cache.New(memory, "fixture:"), disk: disk}
}

func mustScope(t *testing.T, s StorageScope, err error) StorageScope {
	t.Helper()
	if err != nil {
		t.Fatal("scope", err)
	}
	return s
}

func scopedFixture[T any](t *testing.T, f storageFixture, s StorageScope, backend string) *ScopedStorage[T] {
	t.Helper()
	var v *ScopedStorage[T]
	var err error
	if backend == "cache" {
		v, err = NewCacheStorage[T](s, f.cache, time.Minute)
	} else {
		v, err = NewFileStorage[T](s, f.disk)
	}
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func parityScopedStorage(t *testing.T) {
	for _, backend := range []string{"cache", "file"} {
		t.Run(backend, func(t *testing.T) {
			f := newStorageFixture(t)
			s, err := BotScope(1)
			scope := mustScope(t, s, err)
			t.Run("lifecycle and isolation", func(t *testing.T) { checkStorageLifecycle(t, f, scope, backend) })
			t.Run("invalid and corrupt", func(t *testing.T) { checkStorageInvalid(t, f, scope, backend) })
			t.Run("concurrent distinct keys", func(t *testing.T) { checkStorageConcurrent(t, f, scope, backend) })
			t.Run("encoded size boundary", func(t *testing.T) { checkStorageSizeBoundary(t, f, scope, backend) })
		})
	}
	t.Run("TTL exact boundary", checkStorageTTL)
	t.Run("backend failure", checkStorageBackendFailure)
	t.Run("invalid JSON classifications", TestStorageReviewValueErrors)
	registerDatabaseStorageParity(t)
}

func checkStorageLifecycle(t *testing.T, f storageFixture, scope StorageScope, backend string) {
	v := scopedFixture[*int64](t, f, scope, backend)
	if n, found, err := v.Get(f.ctx, "value"); err != nil || found || n != nil {
		t.Fatal("missing", err)
	}
	if err := v.Set(f.ctx, "value", nil); err != nil {
		t.Fatal(err)
	}
	if n, found, err := v.Get(f.ctx, "value"); err != nil || !found || n != nil {
		t.Fatal("null", err)
	}
	zero := int64(0)
	if err := v.Set(f.ctx, "value", &zero); err != nil {
		t.Fatal(err)
	}
	if n, found, err := v.Get(f.ctx, "value"); err != nil || !found || n == nil || *n != 0 {
		t.Fatal("zero", err)
	}
	big := int64(9007199254740993)
	if err := v.Set(f.ctx, "value", &big); err != nil {
		t.Fatal(err)
	}
	if n, found, err := v.Get(f.ctx, "value"); err != nil || !found || n == nil || *n != big {
		t.Fatal("precision", err)
	}
	s2, e2 := BotScope(2)
	c1, e3 := ChatScope(Chat{ID: 1, TelegraphBotID: 1})
	c2, e4 := ChatScope(Chat{ID: 1, TelegraphBotID: 2})
	u1, e5 := UserScope(1, 1)
	u2, e6 := UserScope(2, 1)
	x1, e7 := CustomScope(1, "a.b", "c")
	x2, e8 := CustomScope(1, "a", "b.c")
	x3, e9 := CustomScope(1, "A", "b.c")
	scopes := []StorageScope{mustScope(t, s2, e2), mustScope(t, c1, e3), mustScope(t, c2, e4), mustScope(t, u1, e5), mustScope(t, u2, e6), mustScope(t, x1, e7), mustScope(t, x2, e8), mustScope(t, x3, e9)}
	for i, s := range scopes {
		other := scopedFixture[*int64](t, f, s, backend)
		if _, found, err := other.Get(f.ctx, "value"); err != nil || found {
			t.Fatal("scope collision", i, err)
		}
		n := int64(i + 1)
		if err := other.Set(f.ctx, "value", &n); err != nil {
			t.Fatal(err)
		}
	}
	if err := v.Set(f.ctx, "value.part", &big); err != nil {
		t.Fatal(err)
	}
	if err := v.Forget(f.ctx, "value"); err != nil {
		t.Fatal(err)
	}
	if err := v.Forget(f.ctx, "value"); err != nil {
		t.Fatal("missing forget", err)
	}
	if _, found, err := v.Get(f.ctx, "value"); err != nil || found {
		t.Fatal("forget", err)
	}
	if n, found, err := v.Get(f.ctx, "value.part"); err != nil || !found || n == nil || *n != big {
		t.Fatal("literal dotted key", err)
	}
	for i, s := range scopes {
		n, found, err := scopedFixture[*int64](t, f, s, backend).Get(f.ctx, "value")
		if err != nil || !found || n == nil || *n != int64(i+1) {
			t.Fatal("foreign scope altered", i, err)
		}
	}
}

func checkStorageInvalid(t *testing.T, f storageFixture, scope StorageScope, backend string) {
	v := scopedFixture[string](t, f, scope, backend)
	for _, key := range []string{"", ".", "..", "../escape", "a/b", "a\\b", "C:drive", "a\x00b", "a\nb", strings.Repeat("x", 97), string([]byte{0xff})} {
		if err := v.Set(f.ctx, key, "value"); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid key accepted")
		}
		if _, _, err := v.Get(f.ctx, key); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid read accepted")
		}
		if err := v.Forget(f.ctx, key); !errors.Is(err, ErrInvalidInput) {
			t.Fatal("invalid delete accepted")
		}
	}
	if _, err := CustomScope(1, "../escape", "a"); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid namespace")
	}
	if _, err := CustomScope(1, "a", "/escape"); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid custom ID")
	}
	if _, err := ChatScope(Chat{ID: 1}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid chat scope")
	}
	if _, err := UserScope(1, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid user scope")
	}
	if _, err := BotScope(0); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid bot scope")
	}
	if _, err := NewCacheStorage[string](scope, f.cache, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("zero TTL accepted")
	}
	if _, err := NewCacheStorage[string](scope, f.cache, -time.Second); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("negative TTL accepted")
	}
	if _, err := NewFileStorage[string](StorageScope{}, f.disk); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("empty scope accepted")
	}
	if _, err := NewFileStorage[string](scope, nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("nil disk")
	}
	if _, err := NewCacheStorage[string](scope, nil, time.Second); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("nil cache")
	}
	if err := v.Set(f.ctx, "oversize", strings.Repeat("x", MaxStorageBytes)); !errors.Is(err, ErrStorageValue) {
		t.Fatal("oversize write", err)
	}
	if _, found, err := v.Get(f.ctx, "oversize"); err != nil || found {
		t.Fatal("oversize written")
	}
	path, err := v.key(f.ctx, "invalid")
	if err != nil {
		t.Fatal(err)
	}
	inject := func(raw []byte) {
		t.Helper()
		var err error
		if backend == "cache" {
			err = f.memory.Put(f.ctx, "fixture:"+path, raw, time.Minute)
		} else {
			err = f.disk.Put(f.ctx, path, raw)
		}
		if err != nil {
			t.Fatal("fixture write", err)
		}
	}
	for _, raw := range [][]byte{[]byte("{"), []byte("42"), []byte(`" ` + strings.Repeat("x", MaxStorageBytes) + `"`)} {
		inject(raw)
		if _, found, err := v.Get(f.ctx, "invalid"); err == nil || found {
			t.Fatal("corrupt, incompatible or oversized value treated as miss")
		}
	}
	ctx, cancel := context.WithCancel(f.ctx)
	cancel()
	if err := v.Set(ctx, "cancel", "x"); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled write")
	}
	if _, _, err := v.Get(ctx, "cancel"); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled read")
	}
	if err := v.Forget(ctx, "cancel"); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled delete")
	}
	var absent *ScopedStorage[string]
	if err := absent.Set(f.ctx, "nil", "x"); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("nil storage")
	}

}

func checkStorageConcurrent(t *testing.T, f storageFixture, scope StorageScope, backend string) {
	v := scopedFixture[int](t, f, scope, backend)
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			key := "concurrent-" + strconv.Itoa(i)
			if err := v.Set(f.ctx, key, i); err != nil {
				t.Error(err)
				return
			}
			got, found, err := v.Get(f.ctx, key)
			if err != nil || !found || got != i {
				t.Error("concurrent read", err)
			}
		})
	}
	wg.Wait()
}

func checkStorageTTL(t *testing.T) {
	f := newStorageFixture(t)
	s, err := BotScope(42)
	scope := mustScope(t, s, err)
	c, err := NewCacheStorage[int](scope, f.cache, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	d := scopedFixture[int](t, f, scope, "file")
	if err := c.Set(f.ctx, "ttl", 1); err != nil {
		t.Fatal(err)
	}
	if err := d.Set(f.ctx, "ttl", 1); err != nil {
		t.Fatal(err)
	}
	f.client.Travel(time.Minute - time.Nanosecond)
	if got, found, err := c.Get(f.ctx, "ttl"); err != nil || !found || got != 1 {
		t.Fatal("early expiry", err)
	}
	f.client.Travel(time.Nanosecond)
	if _, found, err := c.Get(f.ctx, "ttl"); err != nil || found {
		t.Fatal("expired cache value", err)
	}
	if got, found, err := d.Get(f.ctx, "ttl"); err != nil || !found || got != 1 {
		t.Fatal("file unexpectedly expired", err)
	}
	if err := c.Set(f.ctx, "ttl", 2); err != nil {
		t.Fatal(err)
	}
	f.client.Travel(30 * time.Second)
	if err := c.Set(f.ctx, "ttl", 3); err != nil {
		t.Fatal(err)
	}
	f.client.Travel(30 * time.Second)
	if got, found, err := c.Get(f.ctx, "ttl"); err != nil || !found || got != 3 {
		t.Fatal("TTL not refreshed", err)
	}
	f.client.Travel(30 * time.Second)
	if _, found, err := c.Get(f.ctx, "ttl"); err != nil || found {
		t.Fatal("refreshed TTL did not expire", err)
	}
}

type failingStorageCache struct {
	cache.Store
}

func (f failingStorageCache) Get(context.Context, string) ([]byte, error) {
	return nil, errors.New("private fixture backend failure")
}
func (f failingStorageCache) Put(context.Context, string, []byte, time.Duration) error {
	return errors.New("private fixture backend failure")
}
func (f failingStorageCache) Forget(context.Context, string) error {
	return errors.New("private fixture backend failure")
}

func checkStorageBackendFailure(t *testing.T) {
	f := newStorageFixture(t)
	s, err := BotScope(1)
	scope := mustScope(t, s, err)
	broken, err := NewCacheStorage[string](scope, cache.New(failingStorageCache{Store: f.memory}, "fixture:"), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		broken.Set(f.ctx, "key", "value"),
		broken.Forget(f.ctx, "key"),
	} {
		if !errors.Is(err, ErrStorage) || strings.Contains(err.Error(), "private fixture") {
			t.Fatal("backend error was not sanitized")
		}
	}
	if _, found, err := broken.Get(f.ctx, "key"); found || !errors.Is(err, ErrStorage) {
		t.Fatal("backend error treated as missing")
	}
}

func checkStorageSizeBoundary(t *testing.T, f storageFixture, scope StorageScope, backend string) {
	v := scopedFixture[string](t, f, scope, backend)
	for _, value := range []string{
		strings.Repeat("x", MaxStorageBytes-2),
		strings.Repeat("<", (MaxStorageBytes-2)/6),
		"Unicode     &",
	} {
		if err := v.Set(f.ctx, "boundary", value); err != nil {
			t.Fatal("valid size boundary rejected", err)
		}
		if got, found, err := v.Get(f.ctx, "boundary"); err != nil || !found || got != value {
			t.Fatal("valid size boundary lost", err)
		}
	}
	if err := v.Set(f.ctx, "boundary", strings.Repeat("<", (MaxStorageBytes-2)/6+1)); !errors.Is(err, ErrStorageValue) {
		t.Fatal("oversized escaped value accepted")
	}
}

func TestStorageReviewValueErrors(t *testing.T) {
	f := newStorageFixture(t)
	scope, err := BotScope(1)
	if err != nil {
		t.Fatal(err)
	}
	for _, backend := range []string{"cache", "file"} {
		t.Run(backend, func(t *testing.T) {
			s := scopedFixture[string](t, f, scope, backend)
			path, err := s.key(f.ctx, "broken")
			if err != nil {
				t.Fatal(err)
			}
			for _, raw := range []string{"{", "42", `{"a":1,"a":2}`, `"` + strings.Repeat("x", MaxStorageBytes) + `"`} {
				if backend == "cache" {
					err = f.memory.Put(f.ctx, "fixture:"+path, []byte(raw), time.Minute)
				} else {
					err = f.disk.Put(f.ctx, path, []byte(raw))
				}
				if err != nil {
					t.Fatal("fixture write", err)
				}
				if _, found, err := s.Get(f.ctx, "broken"); found || !errors.Is(err, ErrStorageValue) {
					t.Errorf("invalid stored value: found=%t, err=%v", found, err)
				}
			}
		})
	}
}
