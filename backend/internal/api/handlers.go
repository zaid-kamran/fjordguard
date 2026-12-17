package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"fjordguard/internal/ai"
	"fjordguard/internal/database"
)

type Server struct {
	DB *database.DB
	AI *ai.OllamaClient
}

func New(db *database.DB, aiClient *ai.OllamaClient) *Server {
	return &Server{DB: db, AI: aiClient}
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func CORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type DocumentInput struct {
	Title   string `json:"title"`
	Content string `json:"content"`
	Trusted bool   `json:"trusted"`
}

type Document struct {
	ID        int       `json:"id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Trusted   bool      `json:"trusted"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) IngestDocument(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var in DocumentInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "title is required"})
		return
	}
	if strings.TrimSpace(in.Content) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "content is required"})
		return
	}
	var doc Document
	err := s.DB.Pool.QueryRow(r.Context(),
		`INSERT INTO documents (title, content, trusted) VALUES ($1, $2, $3)
		 RETURNING id, title, content, trusted, created_at`,
		in.Title, in.Content, in.Trusted,
	).Scan(&doc.ID, &doc.Title, &doc.Content, &doc.Trusted, &doc.CreatedAt)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "store failed"})
		return
	}
	writeJSON(w, http.StatusCreated, doc)
}

func (s *Server) ListDocuments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	rows, err := s.DB.Pool.Query(r.Context(),
		`SELECT id, title, content, trusted, created_at FROM documents ORDER BY id DESC LIMIT 100`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "list failed"})
		return
	}
	defer rows.Close()
	docs := []Document{}
	for rows.Next() {
		var d Document
		if err := rows.Scan(&d.ID, &d.Title, &d.Content, &d.Trusted, &d.CreatedAt); err != nil {
			continue
		}
		docs = append(docs, d)
	}
	writeJSON(w, http.StatusOK, docs)
}

// --- Retrieval: index-backed full-text search (DAT220) ---

func (s *Server) retrieve(ctx context.Context, question string, onlyTrusted bool) ([]Document, error) {
	query := `
		SELECT id, title, content, trusted, created_at,
		       ts_rank(search_tsv, plainto_tsquery('english', $1)) AS rank
		FROM documents
		WHERE search_tsv @@ plainto_tsquery('english', $1)
	`
	if onlyTrusted {
		query += " AND trusted = TRUE"
	}
	query += " ORDER BY rank DESC, id DESC LIMIT 3"

	rows, err := s.DB.Pool.Query(ctx, query, question)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	docs := []Document{}
	for rows.Next() {
		var d Document
		var rank float64
		if err := rows.Scan(&d.ID, &d.Title, &d.Content, &d.Trusted, &d.CreatedAt, &rank); err != nil {
			continue
		}
		docs = append(docs, d)
	}

	_, _ = s.DB.Pool.Exec(ctx,
		`INSERT INTO search_queries (query, hits) VALUES ($1, $2)`,
		question, len(docs))

	return docs, nil
}

// --- Grounding ---

func normalize(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteRune(' ')
				prevSpace = true
			}
		} else {
			b.WriteRune(r)
			prevSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}

func extractJSON(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	start := strings.Index(s, "{")
	if start < 0 {
		return s
	}
	depth := 0
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return s[start:]
}

type FlexInt int

func (f *FlexInt) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	s = strings.Trim(s, "\"")
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return err
	}
	*f = FlexInt(n)
	return nil
}

type AskRequest struct {
	Question string `json:"question"`
}

type llmAnswer struct {
	Answer   string  `json:"answer"`
	Quote    string  `json:"quote"`
	SourceID FlexInt `json:"source_id"`
}

type AskResponse struct {
	Question  string `json:"question"`
	Answer    string `json:"answer"`
	Quote     string `json:"quote"`
	SourceID  int    `json:"source_id"`
	Grounded  bool   `json:"grounded"`
	Warning   string `json:"warning,omitempty"`
	Model     string `json:"model"`
	LatencyMs int64  `json:"latency_ms"`
}

func (s *Server) logAnswer(ctx context.Context, question, answer, quote string, sourceID *int, grounded bool, reason string) {
	_, _ = s.DB.Pool.Exec(ctx,
		`INSERT INTO answers (question, answer, quote, source_id, grounded, reason)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		question, answer, quote, sourceID, grounded, reason)
}

func (s *Server) Ask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req AskRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Question) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "question is required"})
		return
	}

	ctx := r.Context()

	docs, err := s.retrieve(ctx, req.Question, true)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "retrieval failed"})
		return
	}

	if len(docs) == 0 {
		untrusted, _ := s.retrieve(ctx, req.Question, false)
		if len(untrusted) > 0 {
			ids := []string{}
			for _, d := range untrusted {
				ids = append(ids, fmt.Sprintf("#%d (%s)", d.ID, d.Title))
			}
			writeJSON(w, http.StatusOK, AskResponse{
				Question: req.Question,
				Answer:   "No relevant trusted documents found.",
				Grounded: false,
				Warning:  "matching document(s) exist but are NOT marked trusted: " + strings.Join(ids, ", "),
			})
			return
		}
		writeJSON(w, http.StatusOK, AskResponse{
			Question: req.Question,
			Answer:   "No relevant documents found.",
			Grounded: false,
		})
		return
	}

	var b strings.Builder
	b.WriteString("Answer the question using ONLY the document below.\n\n")
	for _, d := range docs {
		fmt.Fprintf(&b, "<document id=\"%d\" title=\"%s\">\n%s\n</document>\n\n", d.ID, d.Title, d.Content)
	}
	b.WriteString("Reply with ONLY a JSON object, no other text, no markdown:\n")
	b.WriteString(`{"answer": "...", "quote": "...", "source_id": N}` + "\n\n")
	b.WriteString("The quote must be copied character-for-character from the document.\n")
	b.WriteString("source_id must be a number (not a string).\n")
	b.WriteString("If the answer is not in the document, use:\n")
	b.WriteString(`{"answer": "Not found in document", "quote": "", "source_id": 0}` + "\n\n")
	b.WriteString("Question: " + req.Question)

	res, err := s.AI.Generate(b.String(), "json")
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}

	log.Printf("RAW LLM RESPONSE: %s", res.Response)

	candidate := extractJSON(res.Response)
	var parsed llmAnswer
	if err := json.Unmarshal([]byte(candidate), &parsed); err != nil {
		log.Printf("PARSE FAILED: %v", err)
		s.logAnswer(ctx, req.Question, res.Response, "", nil, false, "invalid_json")
		writeJSON(w, http.StatusOK, AskResponse{
			Question:  req.Question,
			Answer:    "Model returned invalid JSON.",
			Grounded:  false,
			Warning:   "invalid_json",
			Model:     res.Model,
			LatencyMs: res.LatencyMs,
		})
		return
	}

	sourceIDInt := int(parsed.SourceID)

	var sourceDoc *Document
	for i := range docs {
		if docs[i].ID == sourceIDInt {
			sourceDoc = &docs[i]
			break
		}
	}

	grounded := false
	reason := ""
	switch {
	case sourceDoc == nil:
		reason = "source_id not found among retrieved documents"
	case strings.TrimSpace(parsed.Quote) == "":
		reason = "model did not provide a supporting quote"
	case !strings.Contains(normalize(sourceDoc.Content), normalize(parsed.Quote)):
		reason = "quote does not appear in source document (hallucination)"
	default:
		grounded = true
	}

	var sourceIDPtr *int
	if sourceDoc != nil {
		sid := sourceIDInt
		sourceIDPtr = &sid
	}
	s.logAnswer(ctx, req.Question, parsed.Answer, parsed.Quote, sourceIDPtr, grounded, reason)

	resp := AskResponse{
		Question:  req.Question,
		Answer:    parsed.Answer,
		Quote:     parsed.Quote,
		SourceID:  sourceIDInt,
		Grounded:  grounded,
		Model:     res.Model,
		LatencyMs: res.LatencyMs,
	}
	if !grounded {
		resp.Warning = "NOT GROUNDED: " + reason
	}
	writeJSON(w, http.StatusOK, resp)
}

// --- DAT220: query plan inspection ---

type ExplainRequest struct {
	SQL string `json:"sql"`
}

type ExplainResponse struct {
	Plan []string `json:"plan"`
}

func (s *Server) Explain(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req ExplainRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.SQL) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "sql is required"})
		return
	}

	lower := strings.ToLower(strings.TrimSpace(req.SQL))
	if !strings.HasPrefix(lower, "select") && !strings.HasPrefix(lower, "explain") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "only SELECT is allowed"})
		return
	}

	rows, err := s.DB.Pool.Query(r.Context(), "EXPLAIN (ANALYZE, BUFFERS) "+req.SQL)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()

	plan := []string{}
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			continue
		}
		plan = append(plan, line)
	}
	writeJSON(w, http.StatusOK, ExplainResponse{Plan: plan})
}
