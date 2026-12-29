# API

Each endpoint is documented here in the same commit that adds it. The full planned list is in section 7 of [SPEC.md](../SPEC.md).

## Conventions

- Base path: `/api/v1`, except for the health checks
- Success: `{"data": ..., "meta": ...}`
- Failure: `{"error": {"code": "...", "message": "...", "fields": ...}}`
- Money and prices are JSON strings, never numbers.
- Lists accept `limit` and `offset`.
- Unknown JSON fields are rejected.
- Every response has an `X-Request-ID` header, which matches `request_id` in the server log.

## Error codes

| Code | Status | Meaning |
|---|---|---|
| `NOT_FOUND` | 404 | The address does not exist |
| `METHOD_NOT_ALLOWED` | 405 | The address exists but not for this method |
| `INTERNAL_ERROR` | 500 | Unexpected failure; details appear only in the server log |
| `NOT_READY` | 503 | A required dependency is unavailable |

## Health

### `GET /healthz`

Reports that the process is running. It checks no dependencies.

```json
{"data":{"status":"alive"}}
```

### `GET /readyz`

Reports whether the API can serve requests. Postgres is required and Redis is not.

| Postgres | Redis | Status | Result |
|---|---|---|---|
| up | up | 200 | `ready` |
| up | down | 200 | `degraded` |
| down | any | 503 | `NOT_READY` |

```json
{"data":{"status":"ready","checks":{"postgres":"up","redis":"up"}}}
```

```json
{"error":{"code":"NOT_READY","message":"A required dependency is unavailable.","fields":{"postgres":"down","redis":"up"}}}
```
