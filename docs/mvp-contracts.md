# MVP contract matrix

This matrix records library integration capabilities, not application migration
or backwards compatibility with any PHP implementation. The fixture consumes
only public Go APIs from a separate module with a temporary local replacement.

| Capability | API | Test evidence | Documentation | Status |
|---|---|---|---|---|
| Package registration and migration | New, From, Store, Migrations | TestPackageRegistration, TestPostgresFresh, TestConsumerIntegration | [persistence](persistence.md) | Implemented |
| Bot and chat persistence and explicit association | Store, UpdateContext.AssociateChat | TestPostgresWebhook, TestConsumerIntegration | [persistence](persistence.md) | Implemented |
| Fluent text/HTML and keyboards | Text, HTML, NewKeyboard, NewButton | TestMessagingWire, TestNotificationMessageRoundTrip, TestConsumerIntegration | [messaging](messaging.md) | Implemented |
| Callback codec and routing | EncodeCallback, DecodeCallback, Action | Callback unit tests, TestWebhookDispatch, TestConsumerIntegration | [messaging](messaging.md) | Implemented |
| Secure webhook management and dispatch | NewWebhook, Routes, RegisterWebhook, DeleteWebhook, WebhookInfo | TestWebhookManagementWire, TestWebhookInfoRequiredFields, TestWebhookRejectedRequests, TestWebhookCommandEntities, TestConsumerIntegration | [webhooks](webhooks.md) | Implemented |
| Deep links and start parameter | StartLink, Command | TestStartLink, TestConsumerIntegration | [notifications](notifications.md) | Implemented |
| Synchronous notification and typed recipient | NewNotificationChannel, NotificationRoute, NewNotificationMessage | TestNotificationMessageValidation, TestConsumerIntegration | [notifications](notifications.md) | Implemented |
| Queue serialization and delivery | Laravel notification.Queue/Notifier.Deliver | TestNotificationMessageRoundTrip, TestConsumerIntegration | [notifications](notifications.md) | Implemented |
| Edit text/markup and callback answer | UpdateContext.EditText, ReplaceKeyboard, Answer | TestWebhookContextPrimitives, TestConsumerIntegration | [webhooks](webhooks.md) | Implemented |
| Failure, cancellation, message ID, no implicit retry | DeliveryError, Send | Messaging failure tests, TestConsumerIntegration | [messaging](messaging.md) | Implemented |
| Unknown/denied chats and repeated updates | Policy, AssociateChat | TestPostgresWebhook, TestConsumerIntegration | [webhooks](webhooks.md) | Implemented |

Run make verify to check every required scenario, with race detection,
module verification, vulnerability scan and no skipped integration tests.
The independent module is created in the disposable cluster directory;
the root go.mod is never rewritten by the fixture. The public Go API is
not exercised against any private consumer repository.

Application authorization, invitation flows, ownership, scheduling,
queue worker deployment and deduplication are not library contracts.
Neither PHP migration nor old routes/callback data are required for
the first Go release.
