package ingestion

import (
    "context"
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
    "errors"
    "fmt"
    "strings"
    "time"

    "fjordguard/internal/database"
)

type DocumentInput struct {
    SourceID *int            `json:"source_id,omitempty"`
    Title    string          `json:"title"`
    Content  json.RawMessage `json:"content"`
    Trusted  bool            `json:"trusted"`
}

type Document struct {
    ID          int       `json:"id"`
    SourceID    *int      `json:"source_id,omitempty"`
    Title       string    `json:"title"`
    Content     string    `json:"content"`
    ContentHash string    `json:"content_hash"`
    Trusted     bool      `json:"trusted"`
    CreatedAt   time.Time `json:"created_at"`
}

func Validate(in DocumentInput) error {
    if strings.TrimSpace(in.Title) == "" {
        return errors.New("title is required")
    }
    if len(in.Content) == 0 {
        return errors.New("content is required")
    }
    var parsed map[string]interface{}
    if err := json.Unmarshal(in.Content, &parsed); err != nil {
        return fmt.Errorf("content must be a valid JSON object: %w", err)
    }
    if len(parsed) == 0 {
        return errors.New("content JSON object must not be empty")
    }
    if _, ok := parsed["id"]; !ok {
        return errors.New("content must include an 'id' field")
    }
    return nil
}

func Hash(content []byte) string {
    sum := sha256.Sum256(content)
    return hex.EncodeToString(sum[:])
}

func Store(ctx context.Context, db *database.DB, in DocumentInput) (Document, error) {
    if err := Validate(in); err != nil {
        recordRun(ctx, db, in, false, err.Error())
        return Document{}, err
    }

    hash := Hash(in.Content)
    var doc Document

    err := db.Pool.QueryRow(ctx,
        `INSERT INTO documents (source_id, title, content, content_hash, trusted)
         VALUES ($1, $2, $3, $4, $5)
         RETURNING id, source_id, title, content, content_hash, trusted, created_at`,
        in.SourceID, in.Title, string(in.Content), hash, in.Trusted,
    ).Scan(&doc.ID, &doc.SourceID, &doc.Title, &doc.Content, &doc.ContentHash, &doc.Trusted, &doc.CreatedAt)
    if err != nil {
        recordRun(ctx, db, in, false, err.Error())
        return Document{}, err
    }

    recordRun(ctx, db, in, true, "")
    return doc, nil
}

func recordRun(ctx context.Context, db *database.DB, in DocumentInput, ok bool, msg string) {
    _, _ = db.Pool.Exec(ctx,
        `INSERT INTO ingestion_runs (source_id, title, success, error_message)
         VALUES ($1, $2, $3, $4)`,
        in.SourceID, in.Title, ok, msg)
}
