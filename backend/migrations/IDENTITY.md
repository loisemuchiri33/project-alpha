# Identity verification (anti–fake-ID)

Migration **006_identity_verification.up.sql** adds:

1. Live selfie + liveness (`liveness_passed`, `liveness_session_id`)
2. Face ↔ ID match (`face_match_passed`, `face_match_score`)
3. IPRS-style check (`iprs_checked`, `iprs_matched`, `iprs_response`)
4. Unique `national_id` / `national_id_hash`
5. `device_bindings` + `device_fingerprint`
6. Staff review via existing `ReviewKYC` + `identity_checks` log

## API

- `POST /api/v1/kyc/identity` — full pipeline (live capture required)
- `GET /api/v1/kyc/can-borrow` — hard gate
- `GET /api/v1/kyc/status` — status + requirements
- `POST /api/v1/admin/users/:id/kyc` — staff approve/reject (control #6)

## Mobile contract

```json
{
  "national_id": "12345678",
  "id_document_url": "https://...",
  "selfie_url": "https://...",
  "liveness_session_id": "live_<sdk_session>",
  "is_live_capture": true,
  "device_fingerprint": "<stable device id>",
  "platform": "android",
  "app_version": "1.0.0",
  "first_name": "Jane",
  "last_name": "Doe"
}
```

- `is_live_capture` must be true (gallery blocked).
- `liveness_session_id` must come from a real liveness SDK session (stub accepts prefix `live_`).

## Production providers

Replace stubs in `internal/identity/service.go`:

- Liveness / face match: Smile Identity, HyperVerge, iProov, etc.
- IPRS: licensed government / CBK-approved identity API

```go
identitySvc.SetProviders(realLiveness, realFaceMatch, realIPRS)
```
