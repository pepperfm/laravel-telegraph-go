package telegraph

import (
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"

	"github.com/go-telegram/bot/models"
)

// Validate the bounded batch before the SDK advances its native offset.
// Reuse the webhook's essential wire checks; the SDK still owns decoding
// and dispatch, and no parallel offset counter or queue is maintained.
func validPollingBatch(raw jsontext.Value) bool {
	var updates []jsontext.Value
	if raw.Kind() != '[' || json.Unmarshal(raw, &updates) != nil {
		return false
	}
	for _, value := range updates {
		if len(value) > MaxWebhookBodyBytes {
			return false
		}
		var head struct {
			ID int64 `json:"update_id"`
		}
		if json.Unmarshal(value, &head) != nil || head.ID <= 0 || head.ID == 1<<63-1 {
			return false
		}
		update, err := decodeWebhookUpdate(value, true)
		if err != nil {
			return false
		}
		// The pinned SDK uses encoding/json, whose case matching differs
		// from the strict webhook decoder. Validate the actual DTO it will
		// dispatch, not just another interpretation of the same bytes.
		var native models.Update
		if stdjson.Unmarshal(value, &native) != nil || native.ID != head.ID {
			return false
		}
		if update == nil {
			if !emptyPollingUpdate(&native) {
				return false
			}
			continue
		}
		if !reflect.DeepEqual(update, &native) {
			return false
		}
		event := UpdateContext{Update: update}
		setTypedContext(&event)
		if !validTypedContext(&event) {
			return false
		}
	}
	return true
}

// A future discriminator unknown to both decoders yields an ID-only DTO.
// Let the SDK settle its offset, but never invoke a typed fallback for it.
func emptyPollingUpdate(update *models.Update) bool {
	return *update == (models.Update{ID: update.ID})
}
