//go:build !integration

package telegraph

import "testing"

// The persistence contract is registered only with the isolated DB build tag.
func registerPersistenceParity(*testing.T) {}

// The database cache contract is registered only with the isolated DB build tag.
func registerDatabaseStorageParity(*testing.T) {}

// Native notification and queue contracts require isolated worker integration.
func registerNotificationParity(*testing.T) {}

// Console workflows require an isolated database.
func registerConsoleParity(*testing.T) {}

// Native package composition requires an isolated database.
func registerLaravelParity(*testing.T) {}
