<!-- parity-pointer:start -->
> **Superseded 2026-12-07.** The verified status of every row in this area is in [`dashboard-parity.md`](./dashboard-parity.md), derived from source and from each item's implementation. The tables below are the earlier derivation, kept for their field-level notes.
<!-- parity-pointer:end -->

# Dashboard Gap Matrix

> Generated as part of WI-1 (INIT-2026-07-01-migrate-framework-dashboard-extension).
> Covers all fields of the ADO SDK `Dashboard` struct in
> `vendor/github.com/microsoft/azure-devops-go-api/azuredevops/v7/dashboard/models.go`.

## Legend

- **covered** — Exposed in the Terraform schema; round-trips correctly.
- **gap-open** — Not in schema; writable field that could be added in a follow-up.
- **gap-deferred** — Not in schema; read-only server-computed field; deferred permanently.
- **out-of-scope** — Explicitly excluded from Terraform management.

---

## Field Matrix

| ADO SDK Field | JSON key | Type | Schema Status | Writable | Notes |
|---------------|----------|------|--------------|----------|-------|
| `Links` | `_links` | `interface{}` | gap-deferred | no | Internal HAL links; read-only navigation metadata. Deferred — no user value. |
| `DashboardScope` | `dashboardScope` | `*DashboardScope` | gap-deferred | no | Derived from whether `team_id` is set. The API infers scope; not user-settable directly. Deferred. |
| `Description` | `description` | `*string` | covered | yes | Exposed as `description` (Optional, Computed). |
| `ETag` | `eTag` | `*string` | gap-deferred | no | Server-managed concurrency token. Deferred — not meaningful to Terraform users. |
| `GroupId` | `groupId` | `*uuid.UUID` | covered (read) | no | Returned as `team_id` on read when team-scoped. Not user-settable directly. |
| `Id` | `id` | `*uuid.UUID` | covered | no | Exposed as `id` (Computed). Set by service at creation time. |
| `LastAccessedDate` | `lastAccessedDate` | `*azuredevops.Time` | gap-deferred | no | Server-computed timestamp. Deferred — no user value. |
| `ModifiedBy` | `modifiedBy` | `*uuid.UUID` | gap-deferred | no | Server-computed identity. Deferred — no user value. |
| `ModifiedDate` | `modifiedDate` | `*azuredevops.Time` | gap-deferred | no | Server-computed timestamp. Deferred — no user value. |
| `Name` | `name` | `*string` | covered | yes | Exposed as `name` (Required). |
| `OwnerId` | `ownerId` | `*uuid.UUID` | covered | no | Exposed as `owner_id` (Computed). Set by service at creation time. |
| `Position` | `position` | `*int` | gap-open | yes | **writable-deferred**: Position of the dashboard within a dashboard group. Deferred — ordering is typically managed manually in the ADO UI. Will be added in a follow-up WI if demanded. |
| `RefreshInterval` | `refreshInterval` | `*int` | covered | yes | Exposed as `refresh_interval` (Optional, Computed). Valid values: `0` (disabled), `5` (minutes). |
| `Url` | `url` | `*string` | gap-deferred | no | Server-provided resource URL. Deferred — not useful in Terraform config. |
| `Widgets` | `widgets` | `*[]Widget` | gap-open | yes | **writable-deferred**: Dashboard widget configuration. Widgets are a complex nested structure. Deferred to a future WI (`betterado_dashboard_widget` or an embedded block) due to the significant schema complexity and the high risk of breaking idempotency with server-side widget ordering. |

---

## Summary of writable gaps

| Field | Rationale for deferral |
|-------|----------------------|
| `Position` | Dashboard ordering is typically managed via the ADO portal UI; the API field is rarely used via IaC. Low demand, low priority. |
| `Widgets` | Widgets have a deep nested schema (positions, sizes, widget-type-specific settings, artifact/query references). Implementing them correctly requires a dedicated WI to avoid idempotency issues from server-side ordering. |

All other fields are either server-computed (read-only) or mapped. The current schema provides full Create/Read/Update/Delete coverage for the user-writable fields that matter in IaC workflows.
