package db

import (
	"context"
	"testing"
)

func TestOpenSQLiteViaURL(t *testing.T) {
	conn, err := Open("sqlite::memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()

	if err := conn.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}
