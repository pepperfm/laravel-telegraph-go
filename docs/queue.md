# Standalone queued requests

Use Laravel Go's native queue for explicit, asynchronous delivery. The
ordinary Telegram client remains synchronous; registering the package
does not start a worker or dispatch any jobs. Native notification.Queue
already owns its own job and must not be wrapped in a QueuedRequest.

Opt in with NewWithQueue instead of New:

```go
options.Packages = []laravel.Package{
    telegraph.NewWithQueue(telegraph.QueueOptions{}),
}
```

The package registers QueuedRequest with the stable job name
telegraph.send-request and payload version 1. Configure the normal Laravel
queue backend, queue tables and worker separately. QueueOptions.Transport
is trusted application code and defaults to the regular SDK transport;
QueueOptions.Files may supply a resolved private Laravel storage disk
for uploads. Neither is serialized. Use equivalent configuration on
dispatchers and workers.

```go
message, err := telegraph.NewNotificationMessage(
    telegraph.MarkdownV2("*Notice*").Silent(),
)
if err != nil {
    return err
}
job, err := telegraph.NewQueuedRequest(route, message, nil)
if err != nil {
    return err
}
_, err = job.Dispatch(ctx)
return err
```

The route contains only the internal bot ID and associated numeric
Telegram chat ID. Standalone requests require an explicit route, without
notification message route overrides. The constructor snapshots the
keyboard and attachment; the worker revalidates the deserialized job and
resolves the current bot/chat from the writer at execution. The caller
must authorize targets, file references and message contents. Native
queue.DispatchSync or queue.From(ctx).OnQueue(...).Dispatch can also
be used with the validated job. The application context and package
registration are required. A sync connection can execute during Dispatch;
a dispatch error does not prove a request was not accepted or sent.
The returned JobID is not a Telegram message ID.

## Supported queued requests

Text, or one photo/document/video/animation/audio/voice/video note/sticker.
The serializable message includes parse mode, reply/thread, silent and
protected options and inline keyboard. Media captions can be empty;
video notes and stickers have no caption or parse mode. Link-preview
suppression is text-only.

```go
job, err := telegraph.NewQueuedRequest(
    route,
    telegraph.NotificationMessage{Text: "Report"},
    &telegraph.QueuedAttachment{
        Kind: telegraph.QueuedDocument,
        Path: "reports/current.pdf",
        Filename: "report.pdf",
    },
)
```

Use a Telegram file ID instead of Path/Filename to reuse existing media.
Only one reference is allowed. Files must be relative, canonical paths on
the configured private disk with safe filenames; the worker opens them
at delivery time and uses the existing bounded SDK upload (50 MiB).
Keep files available and immutable until the job finishes. No raw API
method names, URLs, credentials, request context, readers or file content
are stored in the job. The standalone job contains ordinary JSON (unlike
Laravel's encrypted notification delivery); keep sensitive application
data out of queue payloads and protect the broker/failed-job storage.
Other API operations remain synchronous typed calls; a general-purpose
raw PHP-style request job is intentionally not exposed.

## Failure semantics

Standalone JobOptions uses one attempt and no RetryFor. Every returned
validation, persistence, API or transport failure becomes queue.Fail,
so the worker settles the job permanently rather than blindly resending.
Typed DeliveryError metadata is preserved, including Unknown. Native
notification jobs also receive a terminal control error when this channel
returns a delivery failure. For cancellation errors inside a queue attempt
(including native sync jobs), the adapter preserves CanceledError and
Unknown without unwrapping to a context sentinel: Laravel Go v0.2.0
would otherwise replace the terminal control error and allow retries.
Inspect errors.As for this worker-side error. Pre-dispatch cancellation
and direct notification sends outside attempts retain context error identity.

Laravel owns enqueue/transaction, worker/lease and failed-job storage
semantics. Worker termination, lease expiry, framework timeouts,
manual retries and application-level duplicate dispatch can still cause
loss or duplicate delivery. Never automatically replay an ambiguous send.
No exactly-once guarantee, implicit retry, extra worker or second broker.
