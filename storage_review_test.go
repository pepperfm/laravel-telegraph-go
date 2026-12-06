package telegraph

import (
	"errors"
	"strings"
	"testing"
	"time"
)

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
