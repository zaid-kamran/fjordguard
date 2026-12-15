package main

import (
    "context"
    "encoding/json"
    "fmt"
    "log"
    "net/http"

    "fjordguard/internal/ai"
    "fjordguard/internal/api"
    "fjordguard/internal/database"
)

type HealthResponse struct {
    Status  string `json:"status"`
    Service string `json:"service"`
    Version string `json:"version"`
    DB      string `json:"db"`
}

func healthHandler(db *database.DB) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        dbState := "down"
        if db != nil && db.Pool.Ping(r.Context()) == nil {
            dbState = "ok"
        }
        w.Header().Set("Content-Type", "application/json")
        json.NewEncoder(w).Encode(HealthResponse{
            Status:  "ok",
            Service: "fjordguard-api",
            Version: "0.1.0",
            DB:      dbState,
        })
    }
}

func main() {
    ctx := context.Background()

    db, err := database.Connect(ctx)
    if err != nil {
        log.Fatalf("database connect: %v", err)
    }
    if err := db.Migrate(ctx); err != nil {
        log.Fatalf("database migrate: %v", err)
    }
    fmt.Println("Connected to PostgreSQL, schema is up to date")

    aiClient := ai.New()
    server := api.New(db, aiClient)

    mux := http.NewServeMux()
    mux.HandleFunc("/health", healthHandler(db))
    mux.HandleFunc("/api/documents", func(w http.ResponseWriter, r *http.Request) {
        switch r.Method {
        case http.MethodGet:
            server.ListDocuments(w, r)
        case http.MethodPost:
            server.IngestDocument(w, r)
        default:
            http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
        }
    })
    mux.HandleFunc("/api/ingestion-runs", server.ListIngestionRuns)
    mux.HandleFunc("/api/ask", server.Ask)
    mux.HandleFunc("/api/actions", server.RequestAction)
    mux.HandleFunc("/api/audit", server.ListAudit)
    mux.HandleFunc("/api/tests/prompt-injection", server.RunInjectionTests)

    handler := api.CORSMiddleware(mux)

    fmt.Println("FjordGuard API listening on http://localhost:8080")
    log.Fatal(http.ListenAndServe("0.0.0.0:8080", handler))
}
