# API

No endpoints exist yet. Each one is documented here in the same commit that adds it. The planned list is in section 7 of [SPEC.md](../SPEC.md).

## Conventions

- Base path: `/api/v1`
- Success: `{"data": ..., "meta": ...}`
- Failure: `{"error": {"code": "...", "message": "...", "fields": ...}}`
- Money and prices are JSON strings, never numbers.
- Lists accept `limit` and `offset`.
- Unknown JSON fields are rejected.
