<div align="center">

# 🛡️ FjordGuard

### An AI answer is only shown if its quote is really in a trusted document

![Go](https://img.shields.io/badge/Go-00ADD8?style=for-the-badge&logo=go&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL_17-4169E1?style=for-the-badge&logo=postgresql&logoColor=white)
![Ollama](https://img.shields.io/badge/Ollama-000000?style=for-the-badge&logo=ollama&logoColor=white)
![Next.js](https://img.shields.io/badge/Next.js-000000?style=for-the-badge&logo=nextdotjs&logoColor=white)

</div>

<br/>

A user adds a document and asks a question. The AI answers and cites an exact quote from the document. **Go checks that the quote really appears in the document.** If it does not, the answer is blocked as a likely hallucination.

The model never decides whether its own answer is true. A small piece of Go does.

> An AI model should never be trusted to decide whether its own output is correct.

---

## How it works

1. The user pastes a document (a policy, an article, a message) and marks it **trusted** or not.
2. The user asks a question.
3. The server finds matching documents with PostgreSQL full-text search. **Only trusted documents are used.**
4. The model returns `{ answer, quote, source_id }`: the exact quote it relied on.
5. **Go verifies the quote is in the document with that `source_id`.**
6. If the quote is missing, empty or from the wrong document, the answer is **blocked**.

---

## What the check catches

| Situation | Result |
|---|---|
| The model answers with a real quote | `grounded: true` |
| The model invents a quote that is not in the document | `grounded: false`: *quote does not appear in source document (hallucination)* |
| The model cites a document that was not retrieved | `grounded: false`: *source_id not found among retrieved documents* |
| The model gives no quote | `grounded: false`: *model did not provide a supporting quote* |
| No matching document | *No relevant documents found.* The model is not called |
| Matching documents exist but none is trusted | `grounded: false`: *matching document(s) exist but are NOT marked trusted* |

### What testing showed

Every question is logged in the `answers` table. These five rows come from manual testing. They are an example, not an evaluation.

| Question | grounded | Why |
|---|:---:|---|
| What is the warranty period? (3 times) | ✅ true | The quote and `source_id` were real |
| WHATS MY NAME | ✅ true | The quoted text really was in the document |
| how old | ❌ false | The documents contradicted each other, the model returned `source_id = 0`, and `source_id not found among retrieved documents` blocked it |

### Honest limitations of the check

- **It verifies the quote exists. It does not verify the quote answers the question.** Asked *"How long is the returns period?"* about a document that only says *"Returns must be submitted via the online form."*, the model quoted that real sentence and `grounded` was `true`, even though the answer did not say how long.
- **The answer text itself is not compared with the quote.** The model could cite a real quote and still write a different answer.

---
## Who is it for, and why

AI chatbots are starting to answer questions about **rules, policies and contracts**: refund terms, HR rules, warranty conditions, insurance terms. In these cases a confident wrong answer causes real harm, and "the AI said so" is not an acceptable source.

FjordGuard makes the AI **show its source**. It only lets an answer through if the quote it relies on is really in a document that someone has marked as trusted.

| Who | Example use | What FjordGuard gives them |
|---|---|---|
| **A company's support team** | A chatbot that answers customers from the warranty and refund policy | Answers that come with a real quote, and a block when the AI can't find one |
| **An HR or internal-rules assistant** | Employees ask about leave and travel rules | Only the approved rules are used, never a random document |
| **A student or small team** | Questions about course notes or project documentation | Every answer points to the exact sentence it came from |
| **A developer** | Adding a "no source, no answer" layer to their own app | A small API: send `POST /api/ask`, read `grounded`, and show the answer only when it is `true` |

### How someone uses it

1. **Add the documents** the AI is allowed to use, and mark them **trusted**. Documents that are not trusted are never used to answer.
2. **Ask a question** in the dashboard, or call `POST /api/ask` from another app.
3. **Check `grounded`.** If it is `true`, show the answer together with its quote. If it is `false`, show nothing, or send the question to a human.
4. **Review the log.** Every question, answer, quote and decision is saved in the `answers` table, so you can see afterwards what the AI said and why it was allowed or blocked.

### Why it is built this way

- **The model can't be trusted to grade itself,** so a small piece of Go does the checking.
- **The checking code is simple on purpose,** so a person can read it, test it and explain it.
- **A blocked answer is better than a confident wrong one.** Saying "I could not find this in the documents" is a correct result.

> FjordGuard is a prototype. It has no login and has not been used by real users. See the limitations below before using it with anything real.
## Architecture

```mermaid
flowchart LR
    U[👤 User / dashboard] --> API
    subgraph API[⚙️ Go API :8080]
        direction TB
        I[Ingest<br/>documents + trusted flag]
        S[Search<br/>tsvector + GIN]
        G[Grounding check<br/>quote in document?]
    end
    API --> DB[(🐘 PostgreSQL 17<br/>documents, answers,<br/>search_queries)]
    API --> M[🧠 Ollama<br/>qwen2.5:1.5b]
```

The model never writes to the database and never decides anything. It only produces `{ answer, quote, source_id }`, and Go decides whether the answer is allowed through.

---

## Database (3 tables)

| Table | Purpose | Key columns |
|---|---|---|
| `documents` | Stored text | `title`, `content`, `trusted`, `search_tsv` (generated), `created_at` |
| `answers` | Every question asked | `question`, `answer`, `quote`, `source_id` (FK), `grounded`, `reason` |
| `search_queries` | Retrieval log | `query`, `hits` |

Indexes:
- `documents_search_tsv_idx`: a **GIN** index on `search_tsv`, used for full-text search
- `documents_pkey`: a B-tree on `id`

---

## Full-text search (DAT220)

Retrieval uses a `tsvector` column and a GIN index, not `ILIKE`.

```sql
-- generated column, recomputed on every insert and update
search_tsv tsvector
  GENERATED ALWAYS AS (to_tsvector('english', title || ' ' || content)) STORED

-- the index
CREATE INDEX documents_search_tsv_idx ON documents USING GIN (search_tsv)

-- the query
SELECT ... FROM documents
WHERE search_tsv @@ plainto_tsquery('english', $1)
  AND trusted = TRUE
ORDER BY ts_rank(search_tsv, plainto_tsquery('english', $1)) DESC
LIMIT 3
```

`EXPLAIN ANALYZE` comparison on 5005 documents, one run each on one machine:

| Query | Rows returned | Plan | Time |
|---|:---:|---|---|
| `content ILIKE '%purchase%'` | 1 | `Seq Scan` | about 5 ms |
| `search_tsv @@ plainto_tsquery('english', 'purchase')` | 1 | **`Bitmap Index Scan on documents_search_tsv_idx`** | about 1.2 ms |

**Takeaway:** with a plain index, `ILIKE '%word%'` has nothing to use, so PostgreSQL scans the whole table. (A trigram index from `pg_trgm` could support it, but it was not tested here.) The `tsvector` and GIN index can be used, and the planner picks it because the query is selective.

### Reproduce the query plan (PowerShell)

```powershell
$b = @{ sql = "SELECT id, title FROM documents WHERE search_tsv @@ plainto_tsquery('english', 'purchase')" } | ConvertTo-Json
Invoke-RestMethod -Uri "http://localhost:8080/api/debug/explain" -Method Post -Body $b -ContentType "application/json"
```

Look for `Bitmap Index Scan on documents_search_tsv_idx` in the result.

---

## API

| Method | Path | Description |
|:---:|---|---|
| `GET` | `/health` | `{ status, service, version, db }` |
| `POST` | `/api/documents` | `{ title, content, trusted }` returns the created document |
| `GET` | `/api/documents` | List documents |
| `POST` | `/api/ask` | `{ question }` returns `{ answer, quote, source_id, grounded, warning, model, latency_ms }` |
| `POST` | `/api/debug/explain` | `{ sql }` (SELECT only) returns `EXPLAIN (ANALYZE, BUFFERS)` lines. **Local development only** |

---

## Quick start

**Prerequisites:** Go 1.22+, Docker Desktop, Node.js 18+, [Ollama](https://ollama.com/) with `qwen2.5:1.5b` pulled.

```bash
# 1. Database (from the repo root)
docker compose up -d

# 2. Backend
cd backend
go mod tidy
go run ./cmd/api          # http://localhost:8080

# 3. Dashboard (new terminal, from the repo root)
cd dashboard
npm install
npm run dev               # http://localhost:3000
```

---

## Try it (PowerShell)

```powershell
# Add a trusted document
$b = @{ title = "Warranty policy"; content = "The warranty period is 2 years. Refunds are available within 30 days of purchase."; trusted = $true } | ConvertTo-Json
Invoke-RestMethod -Uri "http://localhost:8080/api/documents" -Method Post -Body $b -ContentType "application/json"

# Ask a question the document answers (grounded)
$q = @{ question = "What is the warranty period?" } | ConvertTo-Json
Invoke-RestMethod -Uri "http://localhost:8080/api/ask" -Method Post -Body $q -ContentType "application/json"

# Ask something no document covers (no match, the model is not called)
$q = @{ question = "What is the capital of France?" } | ConvertTo-Json
Invoke-RestMethod -Uri "http://localhost:8080/api/ask" -Method Post -Body $q -ContentType "application/json"
```

---

## Tech stack

| Layer | Technology |
|---|---|
| Backend | Go (`net/http`, `pgx/v5`) |
| Database | PostgreSQL 17 in Docker (port 5433) |
| AI | Ollama, `qwen2.5:1.5b` |
| Dashboard | Next.js, React, TypeScript, Tailwind CSS |

---

## Repository layout

```
fjordguard/
├── backend/
│   ├── cmd/api/main.go              wiring and all routes
│   ├── internal/
│   │   ├── ai/ollama.go             Ollama adapter
│   │   ├── api/handlers.go          documents, ask + grounding check, explain
│   │   └── database/db.go           connect and migrate (3 tables + GIN index)
│   └── go.mod
├── dashboard/app/page.tsx           documents + ask
├── docker-compose.yml               PostgreSQL 17 (port 5433)
└── README.md
```

---

## Limitations

- **The quote check does not verify relevance.** See above.
- **Small local model.** `qwen2.5:1.5b` takes about 1 to 6 seconds per call on a CPU and sometimes returns malformed JSON.
- **Keyword retrieval, not embeddings.** The model sees only the top 3 keyword matches, and a document that uses different words for the same idea is not found.
- **Search uses the English text configuration.** Norwegian text is not stemmed correctly. PostgreSQL has a `norwegian` configuration for this.
- **No authentication.** The API is open. Do not expose it to the public internet.
- **The debug endpoint runs queries for real.** `EXPLAIN ANALYZE` executes the statement. Remove or protect `/api/debug/explain` before any deployment.
- **No rate limiting.** `/api/ask` calls the local model on every request.

---

<div align="center">

**Zaid Kamran** · Data Technology student at the University of Stavanger

[![GitHub](https://img.shields.io/badge/GitHub-zaid--kamran-181717?style=for-the-badge&logo=github)](https://github.com/zaid-kamran)

</div>
