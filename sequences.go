package telegraph

import (
	"context"
	"fmt"
	"regexp"

	"go.laravel.com/db"
)

// validateAdoption runs on the writer during a maintenance window, before
// application writers are enabled. Runtime Store validation checks DDL only.
func validateAdoption(ctx context.Context) error {
	ctx = db.Writer(ctx).Context(ctx)
	if err := ValidateSchema(ctx); err != nil {
		return err
	}
	botMax, err := db.SelectOne[int64](ctx, "select coalesce(max(id),0) from telegraph_bots")
	if err != nil {
		return safeDBError(err)
	}
	if err := validateSequence(ctx, "telegraph_bots", botMax); err != nil {
		return err
	}
	chatMax, err := db.SelectOne[int64](ctx, "select coalesce(max(id),0) from telegraph_chats")
	if err != nil {
		return safeDBError(err)
	}
	return validateSequence(ctx, "telegraph_chats", chatMax)
}

type sequenceMetadata struct {
	SchemaName   string
	SequenceName string
	IncrementBy  int64
	Minimum      int64
	Maximum      int64
	CacheSize    int64
	Cycle        bool
}

type sequenceState struct {
	LastValue int64
	IsCalled  bool
}

// Names are read from pg_catalog, not from caller input. Restrict names to
// simple identifiers before passing them to Laravel's dotted identifier API.
var simpleIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]*$`)

func validateSequence(ctx context.Context, table string, maxID int64) error {
	meta, err := db.SelectOne[sequenceMetadata](ctx, `select
		n.nspname as schema_name, c.relname as sequence_name,
		s.seqincrement as increment_by, s.seqmin as minimum,
		s.seqmax as maximum, s.seqcache as cache_size, s.seqcycle as cycle
		from pg_catalog.pg_sequence s
		join pg_catalog.pg_class c on c.oid=s.seqrelid
		join pg_catalog.pg_namespace n on n.oid=c.relnamespace
		where s.seqrelid=pg_get_serial_sequence(?, 'id')::regclass`, table)
	if err != nil {
		return safeDBError(err)
	}
	if meta.IncrementBy != 1 || meta.Minimum < 1 || meta.CacheSize != 1 || meta.Cycle ||
		!simpleIdentifier.MatchString(meta.SchemaName) || !simpleIdentifier.MatchString(meta.SequenceName) {
		return fmt.Errorf("%w: unsupported %s ID sequence configuration", ErrSchema, table)
	}
	var state sequenceState
	err = db.Table(meta.SchemaName+"."+meta.SequenceName).
		Select("last_value", "is_called").FirstInto(ctx, &state)
	if err != nil {
		return safeDBError(err)
	}
	next := state.LastValue
	if next < meta.Minimum || next > meta.Maximum {
		return fmt.Errorf("%w: invalid %s ID sequence state", ErrSchema, table)
	}
	if state.IsCalled {
		if next == meta.Maximum {
			return fmt.Errorf("%w: exhausted %s ID sequence", ErrSchema, table)
		}
		next++
	}
	if next <= maxID {
		return fmt.Errorf("%w: %s ID sequence is behind stored IDs", ErrSchema, table)
	}
	return nil
}
