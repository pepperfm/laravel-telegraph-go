//go:build integration

package telegraph

import (
	"strings"
	"testing"
	"time"

	"go.laravel.com/cache"
)

func TestPostgresScopedStorage(t *testing.T) {
	ctx, conn := postgresFixture(t)
	if err := cache.CreateTables(ctx); err != nil {
		t.Fatal("cache table setup", err)
	}
	backend := cache.New(cache.NewDatabaseStore(conn, "cache", conn, "cache_locks"), "fixture:")
	key := strings.Repeat("k", 96)
	scopes := make([]StorageScope, 3)
	for i, botID := range []int64{1, 2, 1} {
		namespace := strings.Repeat("n", 96)
		if i == 2 {
			namespace = strings.Repeat("N", 96)
		}
		scope, err := CustomScope(botID, namespace, strings.Repeat("i", 96))
		if err != nil {
			t.Fatal(err)
		}
		scopes[i] = scope
	}
	for i, scope := range scopes {
		s, err := NewCacheStorage[int](scope, backend, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if _, found, err := s.Get(ctx, key); found || err != nil {
			t.Fatalf("scope %d: unexpected initial read: %v", i, err)
		}
		if err := s.Set(ctx, key, i); err != nil {
			t.Fatalf("scope %d: maximum supported key write: %v", i, err)
		}
	}
	for i, scope := range scopes {
		s, err := NewCacheStorage[int](scope, backend, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if got, found, err := s.Get(ctx, key); err != nil || !found || got != i {
			t.Fatalf("scope %d: roundtrip failed: %v", i, err)
		}
		if err := s.Forget(ctx, key); err != nil {
			t.Fatal(err)
		}
		if _, found, err := s.Get(ctx, key); found || err != nil {
			t.Fatal("forget failed", err)
		}
	}
}

func registerDatabaseStorageParity(t *testing.T) {
	t.Run("native database cache", TestPostgresScopedStorage)
}
