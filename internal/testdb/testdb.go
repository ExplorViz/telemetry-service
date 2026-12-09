// Package testdb provides a ClickHouse database with the schema of the service for integration tests.
//
// The tests run against the ClickHouse instance at the address given by the EXPLORVIZ_TEST_DB_ADDR
// environment variable, for example the one of the compose stack in the .dev directory, and are
// skipped if the variable is not set.
package testdb

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// Environment variables that configure the ClickHouse instance to test against.
const (
	EnvAddr = "EXPLORVIZ_TEST_DB_ADDR"
	EnvUser = "EXPLORVIZ_TEST_DB_USER"
	EnvPass = "EXPLORVIZ_TEST_DB_PASS"
)

// Token is the landscape token to which telemetry belongs unless it specifies another one.
const Token = "test-token"

// Open returns a connection to a new, empty database that has the schema of the .dev directory.
// The database is dropped when the test completes. The test is skipped if no ClickHouse instance is configured.
func Open(t *testing.T) driver.Conn {
	t.Helper()

	addr := os.Getenv(EnvAddr)
	if addr == "" {
		t.Skipf("skipping integration test: %s is not set", EnvAddr)
	}

	user := os.Getenv(EnvUser)
	if user == "" {
		user = "default"
	}
	auth := clickhouse.Auth{Username: user, Password: os.Getenv(EnvPass)}

	ctx := context.Background()

	admin, err := clickhouse.Open(&clickhouse.Options{Addr: []string{addr}, Auth: auth})
	if err != nil {
		t.Fatalf("failed to connect to ClickHouse at %s: %v", addr, err)
	}
	if err := admin.Ping(ctx); err != nil {
		t.Fatalf("failed to reach ClickHouse at %s: %v", addr, err)
	}

	database := fmt.Sprintf("telemetry_test_%d_%d", time.Now().UnixNano(), rand.Uint32())
	if err := admin.Exec(ctx, "CREATE DATABASE "+database); err != nil {
		t.Fatalf("failed to create database: %v", err)
	}

	auth.Database = database
	conn, err := clickhouse.Open(&clickhouse.Options{Addr: []string{addr}, Auth: auth})
	if err != nil {
		t.Fatalf("failed to connect to database %s: %v", database, err)
	}

	t.Cleanup(func() {
		_ = conn.Close()
		if err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+database); err != nil {
			t.Errorf("failed to drop database %s: %v", database, err)
		}
		_ = admin.Close()
	})

	for _, file := range schemaFiles(t) {
		schema, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("failed to read schema: %v", err)
		}
		if err := conn.Exec(ctx, string(schema)); err != nil {
			t.Fatalf("failed to apply schema %s: %v", filepath.Base(file), err)
		}
	}

	return conn
}

// schemaFiles returns the paths of the table definitions in the .dev directory of the repository.
func schemaFiles(t *testing.T) []string {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate the repository")
	}

	files, err := filepath.Glob(filepath.Join(filepath.Dir(thisFile), "..", "..", ".dev", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("found no schema files in the .dev directory: %v", err)
	}
	return files
}
