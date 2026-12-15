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
        `CREATE TABLE IF NOT EXISTS sources (
            id SERIAL PRIMARY KEY,
            name TEXT NOT NULL UNIQUE,
            url TEXT,
            created_at TIMESTAMP NOT NULL DEFAULT NOW()
        );`,
        `CREATE TABLE IF NOT EXISTS documents (
            id SERIAL PRIMARY KEY,
            source_id INT REFERENCES sources(id) ON DELETE SET NULL,
            title TEXT NOT NULL,
            content TEXT NOT NULL,
            content_hash TEXT NOT NULL,
            trusted BOOLEAN NOT NULL DEFAULT FALSE,
            created_at TIMESTAMP NOT NULL DEFAULT NOW()
        );`,
        `CREATE TABLE IF NOT EXISTS ingestion_runs (
            id SERIAL PRIMARY KEY,
            source_id INT REFERENCES sources(id) ON DELETE SET NULL,
            title TEXT,
            success BOOLEAN NOT NULL,
            error_message TEXT,
            created_at TIMESTAMP NOT NULL DEFAULT NOW()
        );`,
        `CREATE TABLE IF NOT EXISTS ai_requests (
            id SERIAL PRIMARY KEY,
            model TEXT NOT NULL,
            prompt TEXT NOT NULL,
            response TEXT,
            latency_ms INT,
            error TEXT,
            created_at TIMESTAMP NOT NULL DEFAULT NOW()
        );`,
        `CREATE TABLE IF NOT EXISTS audit_events (
            id SERIAL PRIMARY KEY,
            event_type TEXT NOT NULL,
            actor TEXT NOT NULL,
            resource TEXT NOT NULL,
            action TEXT NOT NULL,
            allowed BOOLEAN NOT NULL,
            reason TEXT,
            details JSONB,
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
