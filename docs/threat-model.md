# Threat model (Phase 1 snapshot)

| Threat | Current mitigation | Not solved |
|---|---|---|
| Replay attacks | Signed timestamp, 5 minute tolerance; event-ID dedupe | Clock skew tuning; replay of non-webhook API calls |
| Webhook forgery | HMAC-SHA256, constant-time compare, multiple secrets for rotation | Secret storage/rotation runbook |
| Broken access control | Payments scoped to merchant; wrong merchant gets 404 | `X-Merchant-ID` is not authenticated yet |
| Idempotency-key abuse | Key + request hash; mismatch returns 422 | Per-merchant key quotas and expiry |
| Transaction ID enumeration | Random 96-bit IDs, uniform 404 | Rate limiting |
| Credential leakage | Secrets via environment variables | Secret manager, log scrubbing review |
| Privilege escalation | None yet | RBAC (Phase 4) |
| Denial of service | Body size limit, server timeouts | Rate limiting by account and IP |

Scope note: this demo does not process card data and makes no PCI compliance claim. It models the orchestration and ledger layer.
