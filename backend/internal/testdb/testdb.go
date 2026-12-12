// Package testdb gives tests a fresh, fully migrated MySQL database.
//
// Tests that use it are skipped unless FJ_TEST_MYSQL_DSN is set, for example:
//
//	FJ_TEST_MYSQL_DSN='root:devpass@tcp(127.0.0.1:33306)/?parseTime=true&multiStatements=false'
//
// The DSN must not name a database; each call creates its own database and drops it
// when the test ends.
package testdb

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"familyjournal/backend/internal/db"

	_ "github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
)

// EnvDSN is the environment variable that enables database tests.
const EnvDSN = "FJ_TEST_MYSQL_DSN"

// MigrationsDir returns the absolute path of backend/migrations.
func MigrationsDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "migrations")
}

// New creates a database, runs all migrations and returns a connection to it.
func New(t testing.TB) *sqlx.DB {
	t.Helper()
	conn := Empty(t)
	if err := db.RunMigrations(conn, MigrationsDir()); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return conn
}

// Empty creates a database without running migrations.
func Empty(t testing.TB) *sqlx.DB {
	t.Helper()
	dsn := os.Getenv(EnvDSN)
	if dsn == "" {
		t.Skipf("%s not set; skipping MySQL test", EnvDSN)
	}
	admin, err := sqlx.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open admin connection: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })

	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	name := "fj_test_" + hex.EncodeToString(buf)
	if _, err := admin.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec("DROP DATABASE IF EXISTS " + name) })

	conn, err := sqlx.Open("mysql", withDatabase(dsn, name))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	conn.SetMaxOpenConns(5)
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.Ping(); err != nil {
		t.Fatalf("ping test database: %v", err)
	}
	return conn
}

// withDatabase inserts the database name into a DSN of the form user:pass@tcp(host)/?params.
func withDatabase(dsn, name string) string {
	slash := strings.LastIndex(dsn, "/")
	if slash < 0 {
		return dsn + "/" + name
	}
	rest := dsn[slash+1:]
	if q := strings.Index(rest, "?"); q >= 0 {
		return dsn[:slash+1] + name + rest[q:]
	}
	return dsn[:slash+1] + name
}

// BaseMigrations are the shared migrations every feature depends on (001 to 011).
const BaseMigrations = "012"

// NewFor creates a database with the base migrations (file names below "012") plus the
// named feature migrations, in file name order. Use it in feature tests so that
// unfinished migrations of other features do not break them.
func NewFor(t testing.TB, names ...string) *sqlx.DB {
	t.Helper()
	conn := Empty(t)
	dir := t.TempDir()
	entries, err := os.ReadDir(MigrationsDir())
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	wanted := map[string]bool{}
	for _, n := range names {
		wanted[n] = true
	}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".sql") || (name >= BaseMigrations && !wanted[name]) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(MigrationsDir(), name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatalf("copy %s: %v", name, err)
		}
		delete(wanted, name)
	}
	for n := range wanted {
		t.Fatalf("migration %s not found", n)
	}
	if err := db.RunMigrations(conn, dir); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	return conn
}
