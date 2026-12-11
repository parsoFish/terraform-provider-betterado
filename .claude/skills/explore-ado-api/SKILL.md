---
name: explore-ado-api
description: Find an Azure DevOps REST route and learn its host, api-version, payload shape and quirks with read-only probes before writing provider code. Use before adding or changing a type, when a field round-trips wrong (a perpetual plan diff), or when a service answer is unexpected.
---

# explore-ado-api

Read first, probe second, and only with GET. Rules 9, 10 and 11 of `AGENTS.md` apply to every probe.

## 1. Read before probing

1. Is the surface already covered, blocked or ruled out? `docs/<area>-parity.md` lists the items of an area
   with their status; `docs/gap-registry.md` gives the blocked ones and why.
2. The route: the vendored SDK, `third_party/azure-devops-go-api/azuredevops/v7/<area>/client.go`. The method
   for the operation gives its location ID, api-version (`7.1-preview.N` and so on), route values and query
   parameters; `models.go` in the same package has the payload structs. When the SDK has no method, the
   provider uses a small client in `azuredevops/utils/sdk/<area>/` (rule 8): read a neighbour for the pattern.
3. The host: the service answers on its own host and the SDK routes by client. `dev.azure.com` is the
   organisation host; `vsrm`, `vssps`, `vsaex`, `feeds`, `pkgs`, `almsearch`, `extmgmt`, `vstmr`,
   `auditservice` and `advsec` are service hosts derived by `utils/orgurl` (`ServiceURL`). The wrong host
   answers 404 or 401 and looks like a permissions problem.

## 2. Probe

The credentials are an organisation URL and a personal access token in the environment of your shell:
`AZDO_ORG_SERVICE_URL` and `AZDO_PERSONAL_ACCESS_TOKEN`. The maintainer provides them. If a command reports
them missing, say so and stop: do not look for them, and never read or source `secrets.env` (rule 11).

- Release host (`vsrm`): `scripts/ado-api.sh GET "release/definitions" --project betterado-standing-demo`
  (api-version 7.1 added when absent; `--raw` for unformatted JSON). The script accepts GET only and
  needs `AZDO_ORG_SERVICE_URL` in the form `https://dev.azure.com/<org>`; it refuses any other form.
- Any other host: curl with the token on a descriptor, never on the command line:

```bash
curl -sS -K <(printf 'user = ":%s"\n' "$AZDO_PERSONAL_ACCESS_TOKEN") \
  "${AZDO_ORG_SERVICE_URL%/}/betterado-standing-demo/_apis/git/repositories?api-version=7.1" | jq .
```

- Probe `betterado-standing-demo` only. Never list projects, and never request or print another project's
  data. A list route that spans the organisation is not probed; ask for a fixture-scoped equivalent.
- A write is not probed from a shell. To learn minimal payloads, partial updates or stale-revision
  behaviour, write the acceptance test (`acceptance-test`) and read its failures.
- 429 or 5xx (`utils.ResponseWasTransient`) says nothing about the object: wait and repeat, do not loop fast.
- The portal sends the real payloads. When the SDK and the docs do not show one, watch the browser's network
  tab (filter on `_apis`) on a page of the fixture project and keep the method, URL, api-version and JSON shape.
  Do not copy cookies, `Authorization` headers or tokens (a "copy as cURL" holds them) into any file or message.

## 3. What to find out

- Required against optional fields; what the service defaults or computes (ids, revisions, urls, dates).
- The error shapes: status, `typeKey`, message code (`utils/HttpResponse.go` reads them); what a gone object
  answers (404, or a 400 with a code), and what a missing permission answers (rule 4).
- Whether a secret comes back on read (it does not: `Sensitive`, rule 5), and whether update is partial or
  needs the whole object and a revision.
- What the service adds that the user never wrote: those keys are dropped in `flatten*`.

## Known quirks of the release API

- Host `vsrm`, reached through the release client, never the core client.
- An update with a stale revision answers 400 (`InvalidRequestException`, "old copy of the release pipeline");
  `retryOnStaleRevision` re-reads the revision and retries once (`resource_release_definition_crud_framework.go`).
- An artifact's `definition_reference` comes back with keys the user did not write; `flattenArtifactsFramework`
  drops them with `apiComputedArtifactKeys` (`resource_release_definition_artifacts_framework.go`).
- Layers to map separately: stages (the API's environments) with deploy phases and tasks, approvals, gates,
  retention and execution policies, artifacts, variables and variable groups, triggers.

## Done when

The route, host, api-version, minimal payload, computed fields and error answers are known, and a quirk the
code must handle is written as a comment where the code handles it. Then `add-resource`.
