<div align="center">

# 🛡️ FjordGuard

### An AI answer is only shown if its quote is really in a trusted document

![Go](https://img.shields.io/badge/Go-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL_17-4169E1?style=for-the-badge&logo=postgresql&logoColor=white)
![Ollama](https://img.shields.io/badge/Ollama-000000?style=for-the-badge&logo=ollama&logoColor=white)
![Next.js](https://img.shields.io/badge/Next.js-000000?style=for-the-badge&logo=nextdotjs&logoColor=white)

</div>

<br/>

A user adds documents and asks a question. The AI answers and cites an exact quote. **Go checks that the quote really appears in the document.** If it doesn't, the answer is blocked as a likely hallucination.

> An AI model should never be trusted to decide whether its own output is correct.

## Who is it for

AI chatbots are starting to answer questions about **rules, policies and contracts**: refund terms, HR rules, warranty conditions. A confident wrong answer there causes real harm, and "the AI said so" is not a source.

| Who | Example | What they get |
|---|---|---|
| Support team | A chatbot answering from the refund policy | Answers with a real quote, and a block when none is found |
| HR or internal rules | Employees ask about leave rules | Only approved documents are used |
| Student or small team | Questions about notes or project docs | Every answer points to the exact sentence |
| Developer | Adding "no source, no answer" to an app | Call `POST /api/ask`, show the answer only when `grounded` is `true` |

A blocked answer is better than a confident wrong one. Every question, answer, quote and decision is saved in the `answers` table, so you can see afterwards why it was allowed or blocked.

> FjordGuard is a prototype. It has no login and has not been used by real users.

## How it works

1. The user adds a document and marks it **trusted** or not.
2. The user asks a question.
3. PostgreSQL full-text search finds matching documents. **Only trusted ones are used.**
4. The model returns `{ answer, quote, source_id }`.
5. **Go verifies the quote is in the document with that `source_id`.**
6. If the quote is missing, empty or from the wrong document, the answer is **blocked**.

```mermaid
flowchart LR
    U[👤 User / dashboard] --> API
    subgraph API[⚙️ Go API :8080]
        direction TB
        S[Search<br/>tsvector + GIN]
        G[Grounding check<br/>quote in document?]
    end
    API --> DB[(🐘 PostgreSQL 17)]
    API --> M[🧠 Ollama<br/>qwen2.5:1.5b]
```

The model never writes to the database and never decides anything.

## What the check catches

| Situation | Result |
|---|---|
| Real quote from a retrieved document | `grounded: true` |
| Invented quote | `false`: *quote does not appear in source document (hallucination)* |
| Cites a document that was not retrieved | `false`: *source_id not found among retrieved documents* |
| No quote given | `false`: *model did not provide a supporting quote* |
| Matching documents are not trusted | `false`: *matching document(s) exist but are NOT marked trusted* |
| No matching document | *No relevant documents found.* The model is not called |

**From manual testing** (5 logged questions, an example and not an evaluation): 4 were grounded. One ("how old") was blocked, because the documents contradicted each other and the model returned `source_id = 0`.

**What it does not check:**
- It verifies the quote exists, **not that the quote answers the question.** Asked how long the returns period is, the model quoted *"Returns must be submitted via the online form."* That was a real sentence, so `grounded` was `true`, although it didn't answer.
- The answer text is not compared with the quote.

## Database (3 tables)

| Table | Purpose |
|---|---|
| `documents` | `title`, `content`, `trusted`, `search_tsv` (generated), `created_at` |
| `answers` | `question`, `answer`, `quote`, `source_id` (FK), `grounded`, `reason` |
| `search_queries` | `query`, `hits` |

## Full-text search

Retrieval uses a generated `tsvector` column with a GIN index, not `ILIKE`.

```sql
search_tsv tsvector GENERATED ALWAYS AS (to_tsvector('english', title || ' ' || content)) STORED
CREATE INDEX documents_search_tsv_idx ON documents USING GIN (search_tsv)

SELECT ... FROM documents
WHERE search_tsv @@ plainto_tsquery('english', $1) AND trusted = TRUE
ORDER BY ts_rank(search_tsv, plainto_tsquery('english', $1)) DESC LIMIT 3
```

`EXPLAIN ANALYZE` on 5005 documents, one run each on one machine:

| Query | Plan | Time |
|---|---|---|
| `content ILIKE '%purchase%'` | `Seq Scan` | about 5 ms |
| `search_tsv @@ plainto_tsquery('english', 'purchase')` | `Bitmap Index Scan on documents_search_tsv_idx` | about 1.2 ms |

With a plain index, `ILIKE '%word%'` has nothing to use, so PostgreSQL scans the whole table. (A `pg_trgm` index could support it, but that was not tested.)

## API

| Method | Path | Description |
|:---:|---|---|
| `GET` | `/health` | `{ status, service, version, db }` |
| `POST` | `/api/documents` | `{ title, content, trusted }` returns the created document |
| `GET` | `/api/documents` | List documents |
| `POST` | `/api/ask` | `{ question }` returns `{ answer, quote, source_id, grounded, warning, model, latency_ms }` |
| `POST` | `/api/debug/explain` | `{ sql }` (SELECT only) returns the `EXPLAIN (ANALYZE, BUFFERS)` plan. **Local development only** |

## Quick start

**Needs:** Go 1.22+, Docker Desktop, Node.js 18+, [Ollama](https://ollama.com/) with `qwen2.5:1.5b`.

```bash
docker compose up -d                     # database, from the repo root

cd backend && go mod tidy
go run ./cmd/api                         # http://localhost:8080

cd dashboard && npm install              # new terminal, from the repo root
npm run dev                              # http://localhost:3000
```

Try it in PowerShell:

```powershell
$b = @{ title = "Warranty policy"; content = "The warranty period is 2 years. Refunds are available within 30 days of purchase."; trusted = $true } | ConvertTo-Json
Invoke-RestMethod -Uri "http://localhost:8080/api/documents" -Method Post -Body $b -ContentType "application/json"

$q = @{ question = "What is the warranty period?" } | ConvertTo-Json
Invoke-RestMethod -Uri "http://localhost:8080/api/ask" -Method Post -Body $q -ContentType "application/json"
```

## Limitations

- **Small local model.** `qwen2.5:1.5b` takes 1 to 6 seconds per call on a CPU and sometimes returns malformed JSON.
- **Keyword retrieval, not embeddings.** The model sees only the top 3 matches, and a document that uses different words for the same idea is missed.
- **English text search.** Norwegian text is not stemmed correctly. PostgreSQL has a `norwegian` configuration for this.
- **No login and no rate limiting.** Do not expose the API to the public internet.
- **The debug endpoint runs queries for real.** `EXPLAIN ANALYZE` executes the statement. Remove or protect it before any deployment.

<div align="center">

**Zaid Kamran** · Data Technology student at the University of Stavanger

[![GitHub](https://img.shields.io/badge/GitHub-zaid--kamran-181717?style=for-the-badge&logo=github)](https://github.com/zaid-kamran)

</div>
