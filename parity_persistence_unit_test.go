//go:build !integration

package telegraph

import "testing"

// The persistence contract is registered only with the isolated DB build tag.
func registerPersistenceParity(*testing.T) {}

// The database cache contract is registered only with the isolated DB build tag.
func registerDatabaseStorageParity(*testing.T) {}
