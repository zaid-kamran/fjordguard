package database

import (
    "context"
    "os"
    "time"

    "github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
    Pool *pgxpool.Pool
}

func Connect(ctx context.Context) (*DB, error) {
    url := os.Getenv("DATABASE_URL")
    if url == "" {
        url = "postgres://fjordguard:fjordguard_dev@localhost:5433/fjordguard?sslmode=disable"
    }
    pool, err := pgxpool.New(ctx, url)
    if err != nil {
        return nil, err
    }
    pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
    defer cancel()
    if err := pool.Ping(pingCtx); err != nil {
        return nil, err
    }
    return &DB{Pool: pool}, nil
}

func (d *DB) Migrate(ctx context.Context) error {
    statements := []string{
        `CREATE TABLE IF NOT EXISTS documents (
            id SERIAL PRIMARY KEY,
            title TEXT NOT NULL,
            content TEXT NOT NULL,
            created_at TIMESTAMP NOT NULL DEFAULT NOW()
        );`,
        `CREATE TABLE IF NOT EXISTS answers (
            id SERIAL PRIMARY KEY,
            question TEXT NOT NULL,
            answer TEXT,
            quote TEXT,
            source_id INT REFERENCES documents(id) ON DELETE SET NULL,
            grounded BOOLEAN NOT NULL DEFAULT FALSE,
            reason TEXT,
            created_at TIMESTAMP NOT NULL DEFAULT NOW()
        );`,
    }
    for _, stmt := range statements {
        if _, err := d.Pool.Exec(ctx, stmt); err != nil {
            return err
        }
    }
    return nil
}
