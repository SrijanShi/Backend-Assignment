# Source Asia Backend Assignment

Single Go HTTP service covering both required parts.  
No external dependencies — standard library only.

**AI tools used:** Claude (Anthropic) was used for planning the architecture and reviewing implementation approach.

---

## How to run

```bash
go run .
# or
go build -o server && ./server
```

Default port is `8080`. Override with the `PORT` environment variable:

```bash
PORT=9090 go run .
```

## How to run tests

```bash
go test ./...
```

Includes a concurrency test (`TestRateLimit_ConcurrentSameUser`) that fires 20 parallel goroutines at the same `user_id` and asserts no more than 5 are accepted.

---

## Part 1 — Rate-Limited API

### Endpoints

#### `POST /request`

Accepts a JSON body and enforces a rolling 1-minute rate limit of **5 accepted requests per `user_id`**.

**Request body:**
```json
{
  "user_id": "string (required, non-empty)",
  "payload": "<any JSON value (required)>"
}
```

**Success — `201 Created`:**
```json
{"status": "accepted", "user_id": "alice"}
```

**Rate limited — `429 Too Many Requests`:**
```json
{"error": "rate limit exceeded: maximum 5 requests per minute", "user_id": "alice"}
```

**Invalid input — `400 Bad Request`:**
```json
{"error": "user_id is required and must be non-empty"}
```

**Status code choice:** `201 Created` is returned on acceptance because the endpoint creates a new rate-limit record for the request. `429 Too Many Requests` is the standard HTTP status for rate limiting.

---

#### `GET /stats`

Returns per-user statistics.

**Response schema:**
```json
{
  "users": {
    "<user_id>": {
      "accepted_current_window": 3,
      "rejected_total": 2
    }
  }
}
```

| Field | Description |
|---|---|
| `accepted_current_window` | Accepted requests in the current rolling 1-minute window |
| `rejected_total` | Cumulative rejected requests since server start (not per window) |

---

### Rate limiting design

**Algorithm:** Rolling (sliding) window.  
On every `POST /request`, timestamps of accepted requests older than 60 seconds are pruned. If fewer than 5 remain, the request is accepted and its timestamp recorded. Otherwise the request is rejected with `429`.

This is more precise than a fixed window — a user cannot "double up" at the boundary between two fixed windows.

The window is per `user_id`. Multiple user IDs are tracked independently.

---

### Concurrency safety

All reads and writes to the in-memory store go through a single `sync.Mutex`. Concurrent requests for the same `user_id` are serialised at the store level — no two goroutines can simultaneously count or update the same user's timestamps.

---

### Production limitations

| Limitation | Details |
|---|---|
| Single instance | Rate limit state is held in process memory. Running two instances of this service will each enforce limits independently — a user can hit 5 requests per minute on *each* instance. |
| Restart loses state | All counters reset when the process restarts. Rejected counts and window history are gone. |
| No distributed limiting | Horizontal scaling requires a shared store (e.g. Redis with a sliding window Lua script or a `INCR`/`EXPIRE` pattern). |
| Memory grows with unique users | One entry per user is kept forever. A production service would need periodic cleanup of stale entries. |

---

### curl examples

```bash
# Accept 5 requests
for i in $(seq 1 5); do
  curl -s -X POST http://localhost:8080/request \
    -H 'Content-Type: application/json' \
    -d '{"user_id":"alice","payload":{"x":1}}'
  echo
done

# 6th and 7th → 429
for i in 6 7; do
  curl -s -X POST http://localhost:8080/request \
    -H 'Content-Type: application/json' \
    -d '{"user_id":"alice","payload":{"x":1}}'
  echo
done

# Stats
curl http://localhost:8080/stats

# Validation error (missing user_id)
curl -s -X POST http://localhost:8080/request \
  -H 'Content-Type: application/json' \
  -d '{"payload":42}'
```

---

## Part 2 — Product Catalog

### Endpoints

#### `POST /products`

Creates a new product.

**Request body:**
```json
{
  "name": "Widget A",
  "sku": "SKU-001",
  "image_urls": ["https://cdn.example.com/products/sku-001/img-1.jpg"],
  "video_urls": ["https://cdn.example.com/products/sku-001/demo.mp4"]
}
```

- `name` and `sku` are required and non-empty.
- `image_urls` and `video_urls` are optional arrays of URL strings.
- Duplicate `sku` → **`409 Conflict`** (chosen over 400 to distinguish semantic conflict from bad input).

**Success — `201 Created`** with the full product detail (including the server-assigned `id`).

---

#### `GET /products`

Lists products. **Does not return `image_urls` or `video_urls` arrays** — only counts and an optional thumbnail.

**Query parameters:**

| Parameter | Default | Max | Description |
|---|---|---|---|
| `limit` | 20 | 100 | Number of products per page |
| `offset` | 0 | — | Zero-based offset |

**List item schema:**
```json
{
  "id": "9b2ee50b-...",
  "name": "Widget A",
  "sku": "SKU-001",
  "image_count": 2,
  "video_count": 1,
  "thumbnail_url": "https://cdn.example.com/...",
  "created_at": "2026-05-20T13:41:30Z"
}
```

**Response envelope:**
```json
{
  "products": [...],
  "total": 42,
  "limit": 20,
  "offset": 0
}
```

---

#### `GET /products/{id}`

Returns the full product with all `image_urls` and `video_urls`.  
Unknown `id` → **`404 Not Found`**.

---

#### `POST /products/{id}/media`

Appends URLs to an existing product.

**Request body:**
```json
{
  "image_urls": ["https://cdn.example.com/img4.jpg"],
  "video_urls": []
}
```

- At least one of `image_urls` or `video_urls` must be provided and non-empty.
- Same URL validation rules apply.
- Unknown `id` → **`404 Not Found`**.
- Empty body → **`400 Bad Request`**.

Returns the updated full product detail.

---

### Validation rules

| Rule | Detail |
|---|---|
| `name`, `sku` non-empty | Whitespace-only strings are rejected |
| URL scheme | Must start with `http://` or `https://` |
| URL length | Maximum 2048 characters per URL |
| URLs per request | Maximum 20 per array per request |
| SKU uniqueness | Enforced at create time; checked under write lock |

---

### Data model and performance

**In-memory layout:**

```
products  map[id → Product]      core fields only (id, name, sku, created_at)
media     map[id → mediaEntry]   {imageURLs []string, videoURLs []string}
skuIndex  map[sku → id]          O(1) duplicate check
ids       []string               insertion order, used for pagination
```

Media is stored in a **separate map** from the product core. This is the key performance decision:

- `GET /products` (list): iterates `ids[offset:offset+limit]`, reads only `Product` core + `len(media[id].imageURLs/videoURLs)`. It **never touches the full URL slices** regardless of how many URLs are stored.
- `GET /products/{id}` (detail): reads the full `mediaEntry` and serialises all URLs.

With 1,000 products × 10 images each, `GET /products?limit=20` reads 20 product structs and calls `len()` on 20 URL slices — it does **not** load or serialise the 10,000 URLs.

All list operations use `sync.RWMutex.RLock()` so concurrent reads don't block each other. Writes use the exclusive lock.

---

### What would change in production (PostgreSQL + CDN)

| Concern | In-memory approach | Production approach |
|---|---|---|
| Products table | `map[id → Product]` | `products` table: `id UUID PK`, `name`, `sku UNIQUE`, `created_at` |
| Media table | `map[id → mediaEntry]` | `product_media` table: `id`, `product_id FK`, `url`, `media_type ENUM('image','video')`, `position INT` |
| List query | Iterate slice, call `len()` | `SELECT p.*, COUNT(m) FILTER (type='image') as image_count ... GROUP BY p.id LIMIT ? OFFSET ?` — aggregate counts without fetching URL rows |
| Detail query | Full slice read | `SELECT * FROM product_media WHERE product_id = ?` |
| CDN URLs | Stored as-is | Could store path only, generate signed CDN URLs at read time |
| Pagination | Slice offset | Keyset pagination on `(created_at, id)` for stable large-dataset pages |

---

### curl examples

```bash
# Create a product
curl -s -X POST http://localhost:8080/products \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "Widget A",
    "sku": "SKU-001",
    "image_urls": [
      "https://cdn.example.com/products/sku-001/img-1.jpg",
      "https://cdn.example.com/products/sku-001/img-2.jpg"
    ],
    "video_urls": [
      "https://cdn.example.com/products/sku-001/demo.mp4"
    ]
  }'

# List products (no URL arrays returned)
curl "http://localhost:8080/products?limit=20&offset=0"

# Get full detail (replace <id> with the id from create)
curl http://localhost:8080/products/<id>

# Add more media
curl -s -X POST http://localhost:8080/products/<id>/media \
  -H 'Content-Type: application/json' \
  -d '{"image_urls":["https://cdn.example.com/products/sku-001/img-3.jpg"]}'

# Duplicate SKU → 409
curl -s -w " HTTP %{http_code}" -X POST http://localhost:8080/products \
  -H 'Content-Type: application/json' \
  -d '{"name":"Widget B","sku":"SKU-001"}'

# Unknown product → 404
curl -s -w " HTTP %{http_code}" http://localhost:8080/products/does-not-exist
```

---

### Optional: seed 1,000 products

```bash
for i in $(seq 1 1000); do
  curl -s -o /dev/null -X POST http://localhost:8080/products \
    -H 'Content-Type: application/json' \
    -d "{
      \"name\": \"Product $i\",
      \"sku\": \"SKU-$(printf '%04d' $i)\",
      \"image_urls\": [
        \"https://cdn.example.com/p/$i/1.jpg\",
        \"https://cdn.example.com/p/$i/2.jpg\",
        \"https://cdn.example.com/p/$i/3.jpg\",
        \"https://cdn.example.com/p/$i/4.jpg\",
        \"https://cdn.example.com/p/$i/5.jpg\",
        \"https://cdn.example.com/p/$i/6.jpg\",
        \"https://cdn.example.com/p/$i/7.jpg\",
        \"https://cdn.example.com/p/$i/8.jpg\",
        \"https://cdn.example.com/p/$i/9.jpg\",
        \"https://cdn.example.com/p/$i/10.jpg\"
      ]
    }"
done
# GET /products?limit=20 remains fast — only counts are returned, not all 10,000 URLs
```
