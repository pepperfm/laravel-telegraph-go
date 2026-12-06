//go:build integration

package telegraph

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/model"
)

func postgresFixture(t *testing.T) (context.Context, *db.DB) {
	t.Helper()
	root := os.Getenv("TELEGRAPH_TEST_CLUSTER")
	if filepath.Dir(root) != "/tmp" || !strings.HasPrefix(filepath.Base(root), "telegraph-pg.") {
		t.Fatal("isolated PostgreSQL fixture required; use make integration")
	}
	base := filepath.Base(root)
	if root != filepath.Join("/tmp", base) {
		t.Fatal("invalid fixture path")
	}
	tmp, err := os.OpenRoot("/tmp")
	if err != nil {
		t.Fatal("cannot open temporary directory")
	}
	t.Cleanup(func() {
		if err := tmp.Close(); err != nil {
			t.Error("temporary directory close failed")
		}
	})
	info, err := tmp.Lstat(base)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		t.Fatal("invalid fixture directory")
	}
	fixture, err := tmp.OpenRoot(base)
	if err != nil {
		t.Fatal("cannot open fixture directory")
	}
	t.Cleanup(func() {
		if err := fixture.Close(); err != nil {
			t.Error("fixture directory close failed")
		}
	})
	socket := filepath.Join(root, "socket")
	info, err = fixture.Lstat("socket/.s.PGSQL.5432")
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatal("fixture socket missing")
	}
	u := url.URL{Scheme: "postgres", User: url.User("telegraph_test"), Host: "localhost", Path: "/telegraph_test"}
	u.RawQuery = url.Values{"host": {socket}, "port": {"5432"}, "sslmode": {"disable"}, "connect_timeout": {"3"}}.Encode()
	conn, err := db.Open(db.Config{URL: u.String(), MaxConnections: 12}, postgres.Driver)
	if err != nil {
		t.Fatal("cannot open private PostgreSQL fixture")
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error("fixture close failed")
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)
	ctx = conn.Context(ctx)
	ok, err := db.SelectOne[bool](ctx, `select current_database()='telegraph_test' and current_user='telegraph_test'
		and current_setting('cluster_name')=?
		and inet_server_addr() is null
		and (select datdba=(select oid from pg_roles where rolname=current_user) from pg_database where datname=current_database())
		and not (select rolsuper or rolcreatedb or rolcreaterole from pg_roles where rolname=current_user)`, filepath.Base(root))
	if err != nil || !ok {
		t.Fatal("fixture ownership verification failed")
	}
	execFixture(t, ctx, "drop schema public cascade")
	execFixture(t, ctx, "create schema public authorization telegraph_test")
	return ctx, conn
}

func execFixture(t *testing.T, ctx context.Context, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(ctx, query, args...); err != nil {
		t.Fatalf("fixture SQL failed: %v", err)
	}
}

func runMigrations(t *testing.T, ctx context.Context, conn *db.DB) {
	t.Helper()
	if err := Preflight(ctx); err != nil {
		t.Fatalf("preflight failed: %v", err)
	}
	m := db.Migrator{DB: conn, Migrations: Migrations()}
	if _, err := m.Migrate(ctx); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
}

func fixtureStore(t *testing.T, ctx context.Context, conn *db.DB) *Store {
	t.Helper()
	s, err := NewStore(ctx, conn)
	if err != nil {
		t.Fatalf("store initialization failed: %v", err)
	}
	return s
}

func fixtureBot(t *testing.T, ctx context.Context, s *Store, value string) Bot {
	t.Helper()
	b, created, err := s.FirstOrCreateBot(ctx, value, nil)
	if err != nil || !created || b.ID <= 0 {
		t.Fatalf("bot creation failed: %v", err)
	}
	return b
}

func TestPostgresFresh(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	runMigrations(t, ctx, conn)
	s := fixtureStore(t, ctx, conn)
	b := fixtureBot(t, ctx, s, "fixture-a")
	if b.Name != nil || b.CreatedAt == nil || b.UpdatedAt == nil {
		t.Fatal("bot field mismatch")
	}
	got, err := s.FindBotByToken(ctx, "fixture-a")
	if err != nil || got.ID != b.ID || got.Token != "fixture-a" {
		t.Fatal("bot lookup failed")
	}
	again, created, err := s.FirstOrCreateBot(ctx, "fixture-a", nil)
	if err != nil || created || again.ID != b.ID {
		t.Fatal("bot lookup/create not idempotent")
	}
	if _, err := s.FindChat(ctx, b.ID, "-9007199254740993"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing chat did not return not-found")
	}
	c, created, err := s.FirstOrCreateChat(ctx, b.ID, "-9007199254740993", nil)
	if err != nil || !created || c.ChatID != "-9007199254740993" {
		t.Fatalf("chat create failed: %v", err)
	}
	b2 := fixtureBot(t, ctx, s, "fixture-b")
	c2, created, err := s.FirstOrCreateChat(ctx, b2.ID, c.ChatID, nil)
	if err != nil || !created || c2.ID == c.ID {
		t.Fatal("bot isolation failed")
	}
	loaded, err := model.Query[Chat]().With("bot").Where("id", "=", c.ID).First(ctx)
	if err != nil || loaded.Bot == nil || loaded.Bot.ID != b.ID {
		t.Fatalf("relationship failed: %v", err)
	}
	execFixture(t, ctx, "delete from telegraph_bots where id=?", b.ID)
	if _, err := s.FindChat(ctx, b.ID, c.ChatID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("cascade failed")
	}
	if _, err := s.FindChat(ctx, b2.ID, c.ChatID); err != nil {
		t.Fatal("cascade crossed bot boundary")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.FindBot(canceled, b2.ID); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost")
	}
}

func TestPostgresAdoption(t *testing.T) {
	ctx, conn := postgresFixture(t)
	execFixture(t, ctx, "create table telegraph_bots (id bigserial primary key, token varchar(255) not null unique, name varchar(255), created_at timestamp(0), updated_at timestamp(0))")
	execFixture(t, ctx, "create table telegraph_chats (id bigserial primary key, chat_id varchar(255) not null, name varchar(255), telegraph_bot_id bigint not null references telegraph_bots(id) on delete cascade, created_at timestamp(0), updated_at timestamp(0), unique(chat_id,telegraph_bot_id))")
	execFixture(t, ctx, "create table example_links (id bigint primary key, chat bigint not null references telegraph_chats(id))")
	execFixture(t, ctx, "insert into telegraph_bots(id,token) values(400,?)", "fixture-legacy")
	execFixture(t, ctx, "insert into telegraph_chats(id,chat_id,telegraph_bot_id) values(800,?,400)", "-123")
	execFixture(t, ctx, "insert into example_links values(1,800)")
	execFixture(t, ctx, "select setval(pg_get_serial_sequence('telegraph_bots','id'),400)")
	execFixture(t, ctx, "select setval(pg_get_serial_sequence('telegraph_chats','id'),800)")
	execFixture(t, ctx, "create table migrations (id serial primary key, migration varchar(255) not null, batch integer not null)")
	execFixture(t, ctx, "insert into migrations(migration,batch) values('legacy_schema',1)")
	runMigrations(t, ctx, conn)
	runMigrations(t, ctx, conn)
	s := fixtureStore(t, ctx, conn)
	b, created, err := s.FirstOrCreateBot(ctx, "fixture-legacy", nil)
	if err != nil || created || b.ID != 400 || b.CreatedAt != nil {
		t.Fatal("legacy bot not preserved")
	}
	c, created, err := s.FirstOrCreateChat(ctx, b.ID, "-123", nil)
	if err != nil || created || c.ID != 800 {
		t.Fatal("legacy chat not preserved")
	}
	ref, err := db.SelectOne[int64](ctx, "select chat from example_links where id=1")
	if err != nil || ref != 800 {
		t.Fatal("legacy external reference lost")
	}
	count, err := db.SelectOne[int](ctx, "select count(*) from migrations where migration='legacy_schema'")
	if err != nil || count != 1 {
		t.Fatal("legacy migration record lost")
	}
	if b := fixtureBot(t, ctx, s, "fixture-new"); b.ID <= 400 {
		t.Fatal("sequence not preserved")
	}
}

func TestPostgresInvalidSchema(t *testing.T) {
	ctx, conn := postgresFixture(t)
	execFixture(t, ctx, "create table telegraph_bots (id bigint primary key)")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Fatal("partial schema accepted")
	}
	m := db.Migrator{DB: conn, Migrations: Migrations()}
	if _, err := m.Migrate(ctx); !errors.Is(err, ErrSchema) {
		t.Fatal("partial schema migration did not fail")
	}
	count, err := tableCount(ctx)
	if err != nil || count != 1 {
		t.Fatal("partial schema changed")
	}
	execFixture(t, ctx, "drop table telegraph_bots")
	runMigrations(t, ctx, conn)
	execFixture(t, ctx, "alter table telegraph_chats drop constraint telegraph_chats_chat_id_telegraph_bot_id_key")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Fatal("recorded incompatible schema accepted")
	}
	if _, err := NewStore(ctx, conn); !errors.Is(err, ErrSchema) {
		t.Fatal("store accepted incompatible schema")
	}
}

func TestPostgresTransactionRollback(t *testing.T) {
	ctx, conn := postgresFixture(t)
	m := db.Migrator{DB: conn, Migrations: []db.Migration{{Name: migrationName, Run: func(ctx context.Context) error {
		if err := migrateSchema(ctx); err != nil {
			return err
		}
		return errors.New("fixture failure after schema creation")
	}}}}
	if _, err := m.Migrate(ctx); err == nil {
		t.Fatal("migration failure not returned")
	}
	n, err := tableCount(ctx)
	if err != nil || n != 0 {
		t.Fatal("transaction failed to roll back tables")
	}
	count, err := db.SelectOne[int](ctx, "select count(*) from migrations where migration=?", migrationName)
	if err != nil || count != 0 {
		t.Fatal("failed migration recorded")
	}
	runMigrations(t, ctx, conn)
}

func TestPostgresConcurrentCreate(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	s := fixtureStore(t, ctx, conn)
	type result struct {
		bot, chat int64
		err       error
	}
	const workers = 12
	start := make(chan struct{})
	results := make(chan result, workers)
	for range workers {
		go func() {
			<-start
			b, _, err := s.FirstOrCreateBot(ctx, "fixture-concurrent", nil)
			if err != nil {
				results <- result{err: err}
				return
			}
			c, _, err := s.FirstOrCreateChat(ctx, b.ID, "-123", nil)
			results <- result{bot: b.ID, chat: c.ID, err: err}
		}()
	}
	close(start)
	var first result
	for i := range workers {
		r := <-results
		if r.err != nil {
			t.Errorf("concurrent create failed: %v", r.err)
			continue
		}
		if i == 0 {
			first = r
		}
		if r.bot != first.bot || r.chat != first.chat {
			t.Error("different IDs for the same key")
		}
	}
	bots, err := db.SelectOne[int](ctx, "select count(*) from telegraph_bots")
	if err != nil || bots != 1 {
		t.Fatal("duplicate bots")
	}
	chats, err := db.SelectOne[int](ctx, "select count(*) from telegraph_chats")
	if err != nil || chats != 1 {
		t.Fatal("duplicate chats")
	}
}

func TestPostgresFailure(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	s := fixtureStore(t, ctx, conn)
	b := fixtureBot(t, ctx, s, "fixture-failure")
	got, err := s.FindBot(ctx, b.ID)
	if err != nil || got.ID != b.ID {
		t.Fatal("bot by id failed")
	}
	if _, err := s.FindBot(ctx, b.ID+1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing bot not distinguished")
	}
	if _, _, err := s.FirstOrCreateChat(ctx, b.ID+1, "123", nil); !errors.Is(err, ErrPersistence) {
		t.Fatal("foreign key failure not distinguished")
	}
	if _, err := db.Exec(ctx, "insert into telegraph_bots(token) values(?)", "fixture-failure"); !db.IsUniqueViolation(err) {
		t.Fatal("unique constraint not enforced")
	}
	execFixture(t, ctx, "alter table telegraph_bots alter column id drop default")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Fatal("missing id default accepted")
	}
	if err := conn.Close(); err != nil {
		t.Fatal("fixture close failed")
	}
	if _, err := s.FindBot(ctx, b.ID); !errors.Is(err, ErrPersistence) {
		t.Fatal("closed database failure not returned")
	}
}

func TestPostgresSchemaDrift(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	execFixture(t, ctx, "create index example_chat_lookup on telegraph_chats(chat_id)")
	if err := Preflight(ctx); err != nil {
		t.Fatalf("nonunique index rejected: %v", err)
	}
	execFixture(t, ctx, "alter table telegraph_chats add constraint example_global_chat unique(chat_id)")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Error("global uniqueness accepted")
	}
	if _, err := NewStore(ctx, conn); !errors.Is(err, ErrSchema) {
		t.Error("store accepted global uniqueness")
	}
	execFixture(t, ctx, "alter table telegraph_chats drop constraint example_global_chat")
	execFixture(t, ctx, "create unique index example_global_chat_idx on telegraph_chats(chat_id)")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Error("standalone unique index accepted")
	}
	execFixture(t, ctx, "drop index example_global_chat_idx")
	execFixture(t, ctx, "create unique index example_expression_idx on telegraph_chats(lower(chat_id))")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Error("expression unique index accepted")
	}
	execFixture(t, ctx, "drop index example_expression_idx")
	if err := Preflight(ctx); err != nil {
		t.Fatalf("compatible schema rejected: %v", err)
	}
}

func TestPostgresSequenceAdoption(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	s := fixtureStore(t, ctx, conn)
	b := fixtureBot(t, ctx, s, "fixture-sequence")
	c, _, err := s.FirstOrCreateChat(ctx, b.ID, "123", nil)
	if err != nil {
		t.Fatal("chat create failed")
	}
	for _, tc := range []struct {
		name, statement string
		id              int64
	}{
		{"bot", "select setval(pg_get_serial_sequence('telegraph_bots','id'),?,false)", b.ID},
		{"chat", "select setval(pg_get_serial_sequence('telegraph_chats','id'),?,false)", c.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			execFixture(t, ctx, tc.statement, tc.id)
			if !errors.Is(Preflight(ctx), ErrSchema) {
				t.Error("stale sequence accepted")
			}
			execFixture(t, ctx, tc.statement, tc.id+1)
			if err := Preflight(ctx); err != nil {
				t.Errorf("valid uncalled sequence rejected: %v", err)
			}
		})
	}
	// The migration must also reject stale generators when called without
	// preflight, and it must not advance the generator or record success.
	execFixture(t, ctx, "delete from migrations where migration=?", migrationName)
	execFixture(t, ctx, "select setval(pg_get_serial_sequence('telegraph_bots','id'),?,false)", b.ID)
	m := db.Migrator{DB: conn, Migrations: Migrations()}
	if _, err := m.Migrate(ctx); !errors.Is(err, ErrSchema) {
		t.Fatal("adoption accepted stale sequence")
	}
	state, err := db.SelectOne[sequenceState](ctx, "select last_value,is_called from telegraph_bots_id_seq")
	if err != nil || state.LastValue != b.ID || state.IsCalled {
		t.Fatal("rejected adoption modified sequence")
	}
	count, err := db.SelectOne[int](ctx, "select count(*) from migrations where migration=?", migrationName)
	if err != nil || count != 0 {
		t.Fatal("rejected adoption recorded successful migration")
	}
	execFixture(t, ctx, "select setval(pg_get_serial_sequence('telegraph_bots','id'),9223372036854775807,true)")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Fatal("exhausted sequence accepted")
	}
	execFixture(t, ctx, "select setval(pg_get_serial_sequence('telegraph_bots','id'),?,true)", b.ID)
	runMigrations(t, ctx, conn)
	b2 := fixtureBot(t, ctx, s, "fixture-sequence-next")
	if b2.ID <= b.ID {
		t.Fatal("new bot ID not advanced")
	}
}

func TestPostgresWriterReads(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	s := fixtureStore(t, ctx, conn)
	b := fixtureBot(t, ctx, s, "fixture-revoked")
	execFixture(t, ctx, "create schema stale_reader")
	execFixture(t, ctx, "create table stale_reader.telegraph_bots as select * from telegraph_bots")
	execFixture(t, ctx, "create table stale_reader.telegraph_chats as select * from telegraph_chats")
	execFixture(t, ctx, "delete from telegraph_bots where id=?", b.ID)
	socket := filepath.Join(os.Getenv("TELEGRAPH_TEST_CLUSTER"), "socket")
	u := url.URL{Scheme: "postgres", User: url.User("telegraph_test"), Host: "localhost", Path: "/telegraph_test"}
	q := url.Values{"host": {socket}, "port": {"5432"}, "sslmode": {"disable"}}
	u.RawQuery = q.Encode()
	writer := u.String()
	q.Set("search_path", "stale_reader")
	u.RawQuery = q.Encode()
	replica, err := db.Open(db.Config{URL: writer, ReadHosts: []string{u.String()}}, postgres.Driver)
	if err != nil {
		t.Fatal("replica fixture open failed")
	}
	t.Cleanup(func() {
		if err := replica.Close(); err != nil {
			t.Error("replica close failed")
		}
	})
	rctx := replica.Context(ctx)
	if err := Preflight(rctx); err != nil {
		t.Fatalf("primary preflight failed: %v", err)
	}
	st, err := NewStore(ctx, replica)
	if err != nil {
		t.Fatalf("store initialization failed: %v", err)
	}
	if _, err := st.FindBotByToken(ctx, "fixture-revoked"); !errors.Is(err, sql.ErrNoRows) {
		t.Error("stale credential lookup accepted")
	}
	// Catalog reads must not mix a stale reader with the primary.
	execFixture(t, ctx, "drop table stale_reader.telegraph_chats")
	if err := Preflight(rctx); err != nil {
		t.Fatalf("preflight used stale catalog: %v", err)
	}
	rollback := errors.New("fixture rollback")
	err = db.Transaction(rctx, func(tx context.Context) error {
		created, _, err := st.FirstOrCreateBot(tx, "fixture-transaction", nil)
		if err != nil {
			return err
		}
		if got, err := st.FindBot(tx, created.ID); err != nil || got.ID != created.ID {
			return errors.New("transaction lookup failed")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("transaction failed: %v", err)
	}
	if _, err := st.FindBotByToken(ctx, "fixture-transaction"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("write escaped transaction")
	}
}

func TestPostgresUnsupportedConstraints(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	execFixture(t, ctx, "alter table telegraph_bots add constraint example_name_check check(name is not null) not valid")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Error("additional CHECK accepted")
	}
	if _, err := NewStore(ctx, conn); !errors.Is(err, ErrSchema) {
		t.Error("store accepted additional CHECK")
	}
	execFixture(t, ctx, "alter table telegraph_bots drop constraint example_name_check")
	execFixture(t, ctx, "create table example_extra_bots(id bigint primary key)")
	execFixture(t, ctx, "alter table telegraph_chats add constraint example_extra_fk foreign key(telegraph_bot_id) references example_extra_bots(id)")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Error("additional foreign key accepted")
	}
	execFixture(t, ctx, "alter table telegraph_chats drop constraint example_extra_fk")
	execFixture(t, ctx, "create table example_links(id bigint primary key, chat bigint references telegraph_chats(id))")
	if err := Preflight(ctx); err != nil {
		t.Fatalf("compatible schema with incoming FK rejected: %v", err)
	}
}

func TestPostgresExactIdentifiers(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	s := fixtureStore(t, ctx, conn)
	b := fixtureBot(t, ctx, s, "fixture-AbC")
	if _, _, err := s.FirstOrCreateChat(ctx, b.ID, "@Example", nil); err != nil {
		t.Fatal("chat create failed")
	}
	// Use a second pool with no cached prepared statements for the
	// deliberate live DDL scenario. Otherwise PostgreSQL can reject an
	// invalidated plan before the Go identifier check is exercised.
	socket := filepath.Join(os.Getenv("TELEGRAPH_TEST_CLUSTER"), "socket")
	u := url.URL{Scheme: "postgres", User: url.User("telegraph_test"), Host: "localhost", Path: "/telegraph_test"}
	u.RawQuery = url.Values{"host": {socket}, "port": {"5432"}, "sslmode": {"disable"}, "default_query_exec_mode": {"exec"}}.Encode()
	driftConn, err := db.Open(db.Config{URL: u.String()}, postgres.Driver)
	if err != nil {
		t.Fatal("cannot open drift fixture connection")
	}
	t.Cleanup(func() {
		if err := driftConn.Close(); err != nil {
			t.Error("drift fixture close failed")
		}
	})
	s = fixtureStore(t, ctx, driftConn)
	execFixture(t, ctx, "create collation example_ci (provider=icu, locale='und-u-ks-level2', deterministic=false)")
	execFixture(t, ctx, "create unique index example_ci_idx on telegraph_bots(token collate example_ci)")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Error("nondeterministic unique index accepted")
	}
	execFixture(t, ctx, "drop index example_ci_idx")
	execFixture(t, ctx, "alter table telegraph_bots alter column token type varchar(255) collate example_ci")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Error("nondeterministic token collation accepted")
	}
	if _, err := NewStore(ctx, conn); !errors.Is(err, ErrSchema) {
		t.Error("store accepted nondeterministic collation")
	}
	// A previously opened store must not return a different credential.
	if got, err := s.FindBotByToken(ctx, "fixture-aBc"); !errors.Is(err, sql.ErrNoRows) || got.ID != 0 || got.Token != "" {
		t.Errorf("credential mismatch: err=%v empty=%t", err, got.ID == 0 && got.Token == "")
	}
	if _, _, err := s.FirstOrCreateBot(ctx, "fixture-aBc", nil); !errors.Is(err, ErrSchema) {
		t.Error("create returned different credential")
	}
	if got, err := s.FindBotByToken(ctx, "fixture-AbC"); err != nil || got.ID != b.ID {
		t.Error("exact credential rejected")
	}
	execFixture(t, ctx, "alter table telegraph_bots alter column token type varchar(255) collate \"C\"")
	execFixture(t, ctx, "alter table telegraph_chats alter column chat_id type varchar(255) collate example_ci")
	if !errors.Is(Preflight(ctx), ErrSchema) {
		t.Error("nondeterministic chat collation accepted")
	}
	if got, err := s.FindChat(ctx, b.ID, "@example"); !errors.Is(err, sql.ErrNoRows) || got.ID != 0 {
		t.Error("case-mismatched chat accepted")
	}
	if _, _, err := s.FirstOrCreateChat(ctx, b.ID, "@example", nil); !errors.Is(err, ErrSchema) {
		t.Errorf("chat create mismatch: err=%v", err)
	}
	execFixture(t, ctx, "alter table telegraph_chats alter column chat_id type varchar(255) collate \"C\"")
	if err := Preflight(ctx); err != nil {
		t.Fatalf("deterministic collation rejected: %v", err)
	}
}

func TestPostgresPersistenceParity(t *testing.T) {
	ctx, conn := postgresFixture(t)
	runMigrations(t, ctx, conn)
	s := fixtureStore(t, ctx, conn)
	a := fixtureBot(t, ctx, s, "fixture-persistence-a")
	b := fixtureBot(t, ctx, s, "fixture-persistence-b")
	name := "fixture"
	c, created, err := s.FirstOrCreateChat(ctx, a.ID, "-9007199254740993", &name)
	if err != nil || !created {
		t.Fatal("chat create", err)
	}
	d, created, err := s.FirstOrCreateChat(ctx, b.ID, c.ChatID, nil)
	if err != nil || !created || d.ID == c.ID {
		t.Fatal("chat isolation", err)
	}
	e, _, err := s.FirstOrCreateChat(ctx, a.ID, "9007199254740997", nil)
	if err != nil {
		t.Fatal(err)
	}
	found, err := s.FindChatByID(ctx, a.ID, c.ID)
	if err != nil || found.ChatID != c.ChatID || found.Name == nil || *found.Name != name {
		t.Fatal("internal lookup", err)
	}
	if _, err := s.FindChatByID(ctx, b.ID, c.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("foreign chat accepted")
	}
	if _, err := s.FindChatByID(ctx, a.ID, 999999); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("missing chat")
	}
	chats, err := s.ListChats(ctx, a.ID)
	if err != nil || len(chats) != 2 || chats[0].ID != c.ID || chats[1].ID != e.ID {
		t.Fatal("scoped chat list", err)
	}
	chats, err = s.ListChats(ctx, b.ID)
	if err != nil || len(chats) != 1 || chats[0].ID != d.ID {
		t.Fatal("foreign chat list", err)
	}
	chats, err = s.ListChats(ctx, 999999)
	if err != nil || chats == nil || len(chats) != 0 {
		t.Fatal("empty list", err)
	}
	if _, err := s.ListChats(ctx, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid bot")
	}
	if _, err := s.FindChatByID(ctx, a.ID, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatal("invalid chat")
	}

	loaded, err := model.Query[Bot]().With("chats").Where("id", "=", a.ID).First(ctx)
	if err != nil || len(loaded.Chats) != 2 {
		t.Fatal("native bot relation", err)
	}
	for _, chat := range loaded.Chats {
		if chat.TelegraphBotID != a.ID {
			t.Fatal("relation isolation")
		}
	}
	rollback := errors.New("fixture rollback")
	err = db.Transaction(ctx, func(tx context.Context) error {
		transient, _, err := s.FirstOrCreateChat(tx, a.ID, "999", nil)
		if err != nil {
			return err
		}
		if _, err = s.FindChatByID(tx, a.ID, transient.ID); err != nil {
			return err
		}
		chats, err := s.ListChats(tx, a.ID)
		if err != nil || len(chats) != 3 {
			return errors.New("list escaped active transaction")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal("rollback", err)
	}
	chats, err = s.ListChats(ctx, a.ID)
	if err != nil || len(chats) != 2 {
		t.Fatal("rollback escaped", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.ListChats(canceled, a.ID); !errors.Is(err, context.Canceled) {
		t.Fatal("list cancellation")
	}
	if _, err := s.FindChatByID(canceled, a.ID, c.ID); !errors.Is(err, context.Canceled) {
		t.Fatal("lookup cancellation")
	}
}

func registerPersistenceParity(t *testing.T) {
	t.Run("bot-chat-persistence", func(t *testing.T) {
		t.Run("fresh schema and native relations", TestPostgresFresh)
		t.Run("scoped lookup and transaction", TestPostgresPersistenceParity)
		t.Run("schema adoption", TestPostgresAdoption)
		t.Run("concurrent create", TestPostgresConcurrentCreate)
		t.Run("rollback", TestPostgresTransactionRollback)
		t.Run("writer context", TestPostgresWriterReads)
		t.Run("credential-free route and association", TestPostgresWebhook)
	})
}

func TestPostgresScopedStorage(t *testing.T) {
	ctx, conn := postgresFixture(t)
	if err := cache.CreateTables(ctx); err != nil {
		t.Fatal("cache table setup", err)
	}
	backend := cache.New(cache.NewDatabaseStore(conn, "cache", conn, "cache_locks"), "fixture:")
	key := strings.Repeat("k", 96)
	scopes := make([]StorageScope, 3)
	for i, botID := range []int64{1, 2, 1} {
		namespace := strings.Repeat("n", 96)
		if i == 2 {
			namespace = strings.Repeat("N", 96)
		}
		scope, err := CustomScope(botID, namespace, strings.Repeat("i", 96))
		if err != nil {
			t.Fatal(err)
		}
		scopes[i] = scope
	}
	for i, scope := range scopes {
		s, err := NewCacheStorage[int](scope, backend, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if _, found, err := s.Get(ctx, key); found || err != nil {
			t.Fatalf("scope %d: unexpected initial read: %v", i, err)
		}
		if err := s.Set(ctx, key, i); err != nil {
			t.Fatalf("scope %d: maximum supported key write: %v", i, err)
		}
	}
	for i, scope := range scopes {
		s, err := NewCacheStorage[int](scope, backend, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if got, found, err := s.Get(ctx, key); err != nil || !found || got != i {
			t.Fatalf("scope %d: roundtrip failed: %v", i, err)
		}
		if err := s.Forget(ctx, key); err != nil {
			t.Fatal(err)
		}
		if _, found, err := s.Get(ctx, key); found || err != nil {
			t.Fatal("forget failed", err)
		}
	}
}

func registerDatabaseStorageParity(t *testing.T) {
	t.Run("native database cache", TestPostgresScopedStorage)
}
