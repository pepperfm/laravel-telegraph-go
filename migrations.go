package telegraph

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"go.laravel.com/db"
)

// ErrSchema identifies a missing or incompatible Telegraph schema.
var ErrSchema = errors.New("telegraph: incompatible or missing PostgreSQL schema")

const migrationName = "2026_11_23_185412_telegraph_go_schema"

// Migrations returns the package's forward-only Laravel Go migration.
func Migrations() []db.Migration {
	return []db.Migration{{Name: migrationName, Run: migrateSchema}}
}

func tableCount(ctx context.Context) (int, error) {
	if db.From(ctx).Dialect() != db.Postgres {
		return 0, ErrSchema
	}
	n, err := db.SelectOne[int](ctx, `select
		(to_regclass('telegraph_bots') is not null)::int +
		(to_regclass('telegraph_chats') is not null)::int`)
	return n, safeDBError(err)
}

// Preflight checks an existing schema or permits a fresh installation.
// Call before the Laravel migrator, which skips already recorded names.
func Preflight(ctx context.Context) error {
	ctx = db.Writer(ctx)
	n, err := tableCount(ctx)
	if err != nil {
		return err
	}
	if n != 0 {
		return validateAdoption(ctx)
	}
	hasHistory, err := db.SelectOne[bool](ctx, "select to_regclass('migrations') is not null")
	if err != nil {
		return safeDBError(err)
	}
	if hasHistory {
		recorded, err := db.SelectOne[bool](ctx, "select exists(select 1 from migrations where migration = ?)", migrationName)
		if err != nil {
			return safeDBError(err)
		}
		if recorded {
			return ErrSchema
		}
	}
	return nil
}

func migrateSchema(ctx context.Context) error {
	n, err := tableCount(ctx)
	if err != nil {
		return err
	}
	if n != 0 {
		return validateAdoption(ctx)
	}
	// Static PostgreSQL DDL preserves the legacy schema, including nullable
	// timestamps and bigint sequence-backed IDs.
	if _, err := db.Exec(ctx, `create table telegraph_bots (
		id bigserial primary key,
		token varchar(255) not null unique,
		name varchar(255),
		created_at timestamp(0) without time zone,
		updated_at timestamp(0) without time zone
	)`); err != nil {
		return safeDBError(err)
	}
	if _, err := db.Exec(ctx, `create table telegraph_chats (
		id bigserial primary key,
		chat_id varchar(255) not null,
		name varchar(255),
		telegraph_bot_id bigint not null references telegraph_bots(id) on delete cascade,
		created_at timestamp(0) without time zone,
		updated_at timestamp(0) without time zone,
		unique (chat_id, telegraph_bot_id)
	)`); err != nil {
		return safeDBError(err)
	}
	return ValidateSchema(ctx)
}

// ValidateSchema verifies the required schema before persistence is used.
func ValidateSchema(ctx context.Context) error {
	ctx = db.Writer(ctx)
	n, err := tableCount(ctx)
	if err != nil {
		return err
	}
	if n != 2 {
		return ErrSchema
	}
	ok, err := db.SelectOne[bool](ctx, schemaCheck)
	if err != nil {
		return safeDBError(err)
	}
	if !ok {
		return ErrSchema
	}
	return nil
}

// Inspect actual catalog types and constraints, not migration history. Reject
// unexpected columns rather than guessing how writes should populate them.
const schemaCheck = `
with tables as (
	select 'telegraph_bots'::regclass as oid, 'telegraph_bots' as name
	union all select 'telegraph_chats'::regclass, 'telegraph_chats'
), expected(table_name, column_name, type_name, nullable) as (
	values
	('telegraph_bots','id','bigint',false),
	('telegraph_bots','token','character varying(255)',false),
	('telegraph_bots','name','character varying(255)',true),
	('telegraph_bots','created_at','timestamp',true),
	('telegraph_bots','updated_at','timestamp',true),
	('telegraph_chats','id','bigint',false),
	('telegraph_chats','chat_id','character varying(255)',false),
	('telegraph_chats','name','character varying(255)',true),
	('telegraph_chats','telegraph_bot_id','bigint',false),
	('telegraph_chats','created_at','timestamp',true),
	('telegraph_chats','updated_at','timestamp',true)
), actual as (
	select t.name as table_name, a.attname::text as column_name,
		case when a.atttypid = 'timestamp without time zone'::regtype
			then 'timestamp' else format_type(a.atttypid,a.atttypmod) end as type_name,
		not a.attnotnull as nullable
	from tables t join pg_attribute a on a.attrelid=t.oid
	where a.attnum>0 and not a.attisdropped
), constraints as (
	select t.name as table_name,c.contype,c.confrelid,c.confdeltype,
		c.convalidated,c.condeferrable,c.confupdtype,c.confmatchtype,
		array(select a.attname::text from unnest(c.conkey) with ordinality k(num,ord)
			join pg_attribute a on a.attrelid=c.conrelid and a.attnum=k.num order by k.ord) as cols,
		array(select a.attname::text from unnest(c.confkey) with ordinality k(num,ord)
			join pg_attribute a on a.attrelid=c.confrelid and a.attnum=k.num order by k.ord) as refcols
	from tables t join pg_constraint c on c.conrelid=t.oid
)
select
	not exists(select * from expected except select * from actual)
	and not exists(select * from actual except select * from expected)
	and (select count(*)=2 from tables t join pg_class c on c.oid=t.oid
		where c.relkind='r' and c.relnamespace=current_schema()::regnamespace)
	and pg_get_serial_sequence('telegraph_bots','id') is not null
	and pg_get_serial_sequence('telegraph_chats','id') is not null
	and (select count(*)=2 from tables t
		join pg_attribute a on a.attrelid=t.oid and a.attname='id'
		left join pg_attrdef d on d.adrelid=t.oid and d.adnum=a.attnum
		where a.attidentity in ('a','d')
			or pg_get_expr(d.adbin,d.adrelid)=format('nextval(%L::regclass)',pg_get_serial_sequence(t.name,'id')::regclass::text))
	and not exists(select 1 from tables t join pg_attribute a on a.attrelid=t.oid
		where a.attnum>0 and not a.attisdropped and a.attgenerated<>'')
	and not exists (
		select 1 from tables t join pg_attribute a on a.attrelid=t.oid
		join pg_collation co on co.oid=a.attcollation
		where a.attnum>0 and not a.attisdropped
			and a.attname in ('token','chat_id') and not co.collisdeterministic
	)
	and not exists (
		select 1 from constraints
		where not convalidated or condeferrable or not (
			contype in ('p','u','n')
			or (contype='f' and table_name='telegraph_chats'
				and cols=array['telegraph_bot_id'] and confrelid='telegraph_bots'::regclass
				and refcols=array['id'] and confdeltype='c'
				and confupdtype='a' and confmatchtype='s')
		)
	)
	and (select count(distinct table_name)=2 from constraints where contype='p' and cols=array['id'])
	and exists(select 1 from constraints where table_name='telegraph_bots' and contype='u' and cols=array['token'])
	and exists(select 1 from constraints where table_name='telegraph_chats' and contype='u' and cols=array['chat_id','telegraph_bot_id'])
	and not exists (
		select 1 from tables t join pg_index i on i.indrelid=t.oid
		cross join lateral (
			select array(select a.attname::text
				from unnest(i.indkey) with ordinality k(num,ord)
				join pg_attribute a on a.attrelid=t.oid and a.attnum=k.num
				where k.ord<=i.indnkeyatts order by a.attname::text) as cols
		) keys
		where i.indisunique and (
			not i.indisvalid or not i.indisready or not i.indislive
			or i.indpred is not null or i.indexprs is not null
			or exists (
				select 1 from unnest(i.indcollation) as ic(oid)
				join pg_collation co on co.oid=ic.oid
				where not co.collisdeterministic
			)
			or not (
				keys.cols=array['id']
				or (t.name='telegraph_bots' and keys.cols=array['token'])
				or (t.name='telegraph_chats' and keys.cols=array['chat_id','telegraph_bot_id'])
			)
		)
	)
	and exists(select 1 from constraints where table_name='telegraph_chats' and contype='f'
		and cols=array['telegraph_bot_id'] and confrelid='telegraph_bots'::regclass
		and refcols=array['id'] and confdeltype='c')
`

// validateAdoption runs on the writer during a maintenance window, before
// application writers are enabled. Runtime Store validation checks DDL only.
func validateAdoption(ctx context.Context) error {
	ctx = db.Writer(ctx)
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
