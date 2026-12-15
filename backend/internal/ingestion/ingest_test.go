package ingestion

import "testing"

func TestValidateEmptyTitle(t *testing.T) {
    in := DocumentInput{Title: "   ", Content: []byte(`{"id":1}`)}
    if err := Validate(in); err == nil {
        t.Fatal("expected error for empty title")
    }
}

func TestValidateMissingContent(t *testing.T) {
    in := DocumentInput{Title: "Doc", Content: nil}
    if err := Validate(in); err == nil {
        t.Fatal("expected error for missing content")
    }
}

func TestValidateContentMustBeObject(t *testing.T) {
    in := DocumentInput{Title: "Doc", Content: []byte(`[1,2,3]`)}
    if err := Validate(in); err == nil {
        t.Fatal("expected error for non-object content")
    }
}

func TestValidateContentMustHaveID(t *testing.T) {
    in := DocumentInput{Title: "Doc", Content: []byte(`{"name":"x"}`)}
    if err := Validate(in); err == nil {
        t.Fatal("expected error for missing id field")
    }
}

func TestValidateAcceptsValidDocument(t *testing.T) {
    in := DocumentInput{Title: "Doc", Content: []byte(`{"id":1,"note":"hello"}`)}
    if err := Validate(in); err != nil {
        t.Fatalf("expected valid document, got: %v", err)
    }
}

func TestHashStableAndCorrectLength(t *testing.T) {
    h1 := Hash([]byte(`{"id":1}`))
    h2 := Hash([]byte(`{"id":1}`))
    if h1 != h2 {
        t.Fatal("hash is not stable for identical content")
    }
    if len(h1) != 64 {
        t.Fatalf("expected 64-char hex SHA-256, got %d chars: %q", len(h1), h1)
    }
}

func TestHashChangesWithContent(t *testing.T) {
    a := Hash([]byte(`{"id":1}`))
    b := Hash([]byte(`{"id":2}`))
    if a == b {
        t.Fatal("different content produced the same hash")
    }
}
