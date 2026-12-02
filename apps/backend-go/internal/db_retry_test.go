package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

func TestIsDBUnavailable(t *testing.T) {
	unavailable := []error{
		&pgconn.PgError{Code: "57P01"}, // terminating connection due to administrator command
		&pgconn.PgError{Code: "57P03"}, // the database system is starting up
		fmt.Errorf("query: %w", syscall.ECONNREFUSED),
		io.ErrUnexpectedEOF, // query on a pooled connection Postgres closed (seen in the local restart simulation)
		errors.New("failed to connect to `user=postgres database=family-tree`: dial error: connect: connection refused"),
	}
	for _, err := range unavailable {
		if !isDBUnavailable(err) {
			t.Errorf("should be unavailable: %v", err)
		}
	}
	available := []error{nil, gorm.ErrRecordNotFound, &pgconn.PgError{Code: "23505"}, errSessionInvalid, context.Canceled}
	for _, err := range available {
		if isDBUnavailable(err) {
			t.Errorf("should not be unavailable: %v", err)
		}
	}
}

func TestWithDBRetry(t *testing.T) {
	calls := 0
	got, err := withDBRetry(context.Background(), func(context.Context) (int, error) {
		calls++
		if calls < 3 {
			return 0, &pgconn.PgError{Code: "57P03"}
		}
		return 42, nil
	})
	if err != nil || got != 42 || calls != 3 {
		t.Fatalf("retried until up: got %d, err %v, calls %d", got, err, calls)
	}

	calls = 0
	_, err = withDBRetry(context.Background(), func(context.Context) (int, error) {
		calls++
		return 0, gorm.ErrRecordNotFound
	})
	if !errors.Is(err, gorm.ErrRecordNotFound) || calls != 1 {
		t.Fatalf("other errors are not retried: err %v, calls %d", err, calls)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls = 0
	_, err = withDBRetry(ctx, func(context.Context) (int, error) {
		calls++
		return 0, syscall.ECONNREFUSED
	})
	if err == nil || calls != 1 {
		t.Fatalf("a cancelled request stops waiting: err %v, calls %d", err, calls)
	}
}
