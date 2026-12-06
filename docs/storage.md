# Scoped storage

Use the application's configured Laravel Go cache or private disk. The
adapter stores typed JSON, not serialized framework models. A scope contains
the internal persisted bot ID plus an entity kind and identifier; it never
contains a bot token. The caller must authorize the entity before constructing
the scope. Storage does not query the database or create bots/chats.

```go
scope, err := telegraph.ChatScope(chat)
if err != nil {
    return err
}
state, err := telegraph.NewFileStorage[ChatState](scope, storage.From(ctx))
if err != nil {
    return err
}
return state.Set(ctx, "state", ChatState{Step: 1})
```

For cache-backed state, use
`telegraph.NewCacheStorage[ChatState](scope, cache.From(ctx), time.Hour)`.
Pass configured native handles and the correct application context. The
caller owns their configuration, availability and cleanup. Prefer resolved
handles such as cache.From(ctx) and storage.From(ctx). Native lazy handles
(cache.Use, storage.Use) require a valid Laravel application context and
configured store/disk on every call; Laravel can panic when those
preconditions are violated. This is a caller configuration error, not
a recoverable backend operation error. Use a private
disk, not an HTTP-public filesystem. Constructors do not perform I/O.

## Scopes and keys

- BotScope uses the internal bot ID.
- ChatScope uses the stored chat's internal row ID and bot ID.
- UserScope uses the Telegram user ID and internal bot ID.
- CustomScope uses an explicit namespace, entity ID and internal bot ID.

Each key is a literal independently encoded segment. Dots do not perform
nested object updates; use a typed struct for grouped state. Scope segments
and keys are nonempty valid UTF-8 of at most 96 bytes, without path separators,
drive separators, control characters or standalone dot segments. Lowercase
hex encoding prevents ambiguous delimiters and collisions on case-insensitive
filesystems. File storage uses the encoded logical path. Cache keys hash the complete
versioned logical path with SHA-256, producing a fixed 77-byte key before
Laravel adds its configured cache prefix. This fits the native database
cache's 255-character key column with ordinary prefixes; the caller must
keep its configured prefix within the backend's key-length budget. The
versioned prefix is reserved for this library. This is not
compatible with PHP Telegraph's serialized storage or automatic Eloquent
model hydration; explicitly store IDs and resolve models via Store.

## Lifecycle and errors

Set replaces one value, Get returns (value, found, error), Forget removes
only that key and succeeds for missing keys. A stored null (use pointer
types) or zero is distinct from a missing value. The JSON size limit is
1 MiB per key after encoding. File reads use the native bounded reader.
Cache reads use native Get and bound the returned JSON before typed decoding;
backend response limits are configured on the backend itself. Malformed or
incompatible data returns an error, never a successful miss. Backend errors
are sanitized as ErrStorage; invalid JSON values and oversized typed values
use ErrStorageValue. Cancellation and deadlines retain context identity.

Cache requires an explicit positive TTL and refreshes it on Set. Missing and
expired entries return found=false. Laravel's nonpositive TTL deletes a key;
the adapter rejects it instead of silently losing data. Cache forever is
not emulated. Use a non-memoized cache when TTL must be observed on every
read: native cache.Memo() retains values and misses within a unit of work
and can return a cached value after its backend TTL expires. File storage has no TTL and persists until explicit Forget or
external disk cleanup. This matches the durable file use case without an
expiry daemon or read-modify-write entity file.

The adapter relies on native backend concurrency semantics. Independent
keys never rewrite one shared entity file. There is no atomic read-modify-
write or transaction across keys, and no global flush, automatic deletion
on bot removal, or synchronization between cache and file stores.
