package database

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Open creates a Postgres pool and verifies it before the API starts.
func Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}

	return pool, nil
}
