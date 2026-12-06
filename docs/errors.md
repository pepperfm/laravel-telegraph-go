# Error contract

Operations return native typed results and Go errors. A successful send
returns a validated SDK Message with its Telegram message ID. No raw
response wrapper or PHP exception hierarchy is needed.

```go
var delivery *telegraph.DeliveryError
if errors.As(err, &delivery) {
    // Safe scalar metadata only. Never blindly replay a failed send.
    log.Info("telegram delivery", "kind", delivery.Kind,
        "code", delivery.Code, "unknown", delivery.Unknown)
}
```

| Kind | Meaning |
| --- | --- |
| ValidationError | Invalid input; rejected before the request |
| TransportError | Transport or stream failure |
| HTTPError | HTTP status does not establish a successful API result |
| APIError | Telegram returned a valid failure envelope |
| ProtocolError | Invalid response shape, envelope or typed result |
| CanceledError | Caller cancellation or deadline |

HTTPStatus and Code are distinct. RetryAfter is seconds, MigrateToChatID
is an exact signed int64. errors.Is supports the known SDK API sentinels
(400, 401, 403, 404, 409, 429), ErrInvalidInput and cancellation sentinels
where applicable. Unknown is conservative: a mutating request may have
reached Telegram even though the result is unusable. A valid 4xx API
rejection normally has Unknown=false; server failures, malformed responses,
transport errors and cancellation after sending are ambiguous. RetryAfter
and migration metadata are information, not automatic retry authorization.
A binary GET or writer failure is not an ambiguous message send.
DownloadFile returns partial bytes written and never closes a caller writer.

Persistence uses ErrInvalidInput, ErrSchema, ErrPersistence, sql.ErrNoRows
and context errors. Scoped storage uses ErrStorage and ErrStorageValue.
Queue failures retain safe DeliveryError metadata; see [Queue](queue.md)
and [Notifications](notifications.md) for the documented cancellation
sentinel exception at the native worker boundary. Webhook HTTP responses
use status codes without exposing handler, persistence or Telegram errors.
Invalid native DTOs and unsupported SDK features are rejected by the
existing operation validators; Go's static types replace PHP magic-method
and factory exceptions. File readers, file sizes, paths and upload
budgets are validated where possible; image dimensions and media format
semantics requiring content interpretation are left to Telegram and
surface through the safe API error contract.

## Diagnostics

Use ClientOptions.Diagnostics for opt-in synchronous HTTP envelope status
metadata. It receives only status, safe kind and API code, no raw body,
URL, credentials or application text. It runs once per API exchange, not
for preflight validation, post-envelope typed result validation, or the
binary GET. Callbacks are trusted application code and must be concurrency
safe. This replaces PHP dump/dd without dumping secrets, terminating the
process or introducing a second transport. A success diagnostic means
the envelope passed validation, not that every typed operation result
has been validated. Always inspect the operation's returned error.

Both API and binary HTTP clients share a response-shape guard: nil
responses, nil/typed-nil bodies and invalid final statuses fail safely;
a response accompanying a transport error is closed. Binary responses
are still streamed with the file client's deadline. The library cannot
repair a transport or application callback that panics or blocks
indefinitely; supply a correct, concurrency-safe implementation.
