package app

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// The production Postgres is serverless (Railway "sleep"): it stops after a while without traffic and starts
// again on the next connection, which takes about 3-5 seconds. Until it is up, connections are refused, and
// connections open at shutdown end with 57P01. Those requests are worth retrying instead of failing.

// dbRestartWait bounds how long one request waits for Postgres to come back.
const dbRestartWait = 8 * time.Second

// isDBUnavailable reports whether err means Postgres could not be reached or was restarting, as opposed to
// a query error. Nothing was committed in that case, so the request can be retried.
func isDBUnavailable(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "57P01", "57P02", "57P03": // admin_shutdown, crash_shutdown, cannot_connect_now (starting up)
			return true
		}
		return false
	}
	// pgx marks errors raised before anything reached the server (such as a pooled connection that
	// Postgres closed at shutdown: "conn closed") as safe to retry.
	if pgconn.SafeToRetry(err) {
		return true
	}
	// A pooled connection that Postgres closed at shutdown fails the next query with EOF.
	if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
		return true
	}
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) {
		return true
	}
	var netErr *net.OpError
	if errors.As(err, &netErr) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "failed to connect to") || strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "the database system is starting up") || strings.Contains(msg, "the database system is shutting down")
}

// withDBRetry runs fn, and runs it again while Postgres is unavailable, for up to dbRestartWait. fn must be
// safe to repeat: a read, or a transaction that failed before committing.
func withDBRetry[T any](ctx context.Context, fn func(ctx context.Context) (T, error)) (T, error) {
	deadline := time.Now().Add(dbRestartWait)
	delay := 300 * time.Millisecond
	for {
		v, err := fn(ctx)
		if !isDBUnavailable(err) || time.Now().Add(delay).After(deadline) {
			return v, err
		}
		select {
		case <-ctx.Done():
			return v, err
		case <-time.After(delay):
		}
		if delay < 2*time.Second {
			delay *= 2
		}
	}
}
