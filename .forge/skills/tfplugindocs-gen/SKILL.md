---
name: tfplugindocs-gen
description: Regenerate the Terraform Registry documentation for the betterado provider from the schema, then restore the hand-kept pages tfplugindocs deletes. Use this as the in-cycle `docs` release step whenever a resource/data-source schema changes — a schema change is NOT done until the published docs describe it.
when_to_use: Any cycle that adds or changes a resource/data-source attribute, before the PR is opened (the `releaseProcess` docs step + the "Registry docs current" standing AC).
tier: sonnet
---

# tfplugindocs-gen — registry docs finalise step

## Purpose

Keep the published Terraform Registry docs in lockstep with the provider schema.
`tfplugindocs` derives `docs/resources/*.md` and `docs/data-sources/*.md` from the
Go schema, the `examples/` tree, and `templates/`. A schema change that the docs
don't describe is invisible to Registry consumers — so docs are part of "done".

## When to use

- A cycle added or changed an attribute on a `betterado_*` resource or data source.
- The `releaseProcess` `docs` step (in-cycle) runs.
- The "Registry docs current" standing acceptance criterion must be satisfied
  before the PR opens.

## Workflow

1. **Regenerate** — `make docs` (pinned `TFPLUGINDOCS_VERSION`, runs
   `tfplugindocs generate --provider-name betterado`, then `git checkout -- docs/guides/`
   itself, so the guides come back without a separate step).
2. **Restore the hand-kept pages** — the Makefile target restores ONLY `docs/guides/`.
   The five hand-kept pages `git ls-files 'docs/**/betterado_*'` are not generated, so
   `make docs` deletes them and does not restore them: `git checkout --` those paths.
3. **Refresh examples** — for a new/changed resource, add or update
   `examples/resources/betterado_<resource>/resource.tf` (the example the generated doc
   embeds; page templates live in `templates/`). The doc body pulls from here, so a stale example = a stale doc.
4. **Verify the diff** — `git status docs/ examples/` should show ONLY the
   resource/data-source files that match this cycle's schema change. An unexpected
   doc churn (e.g. every resource) usually means a tfplugindocs version drift.
5. **Commit** the regenerated docs + examples as part of the cycle.

## Hard rules

- NEVER hand-edit generated pages in `docs/resources/` or `docs/data-sources/` (all but
  the five hand-kept `betterado_*.md` pages).
  Edit the schema descriptions / examples / templates instead, then regenerate.
- ALWAYS check `git status docs/` after `make docs` and restore the five hand-kept
  `docs/**/betterado_*.md` pages.
- The provider name is `betterado` (not `azuredevops`).

## Done when

`make docs` ran, `docs/guides/` and the five hand-kept pages are restored, the changed resource/data-source doc
describes every new/changed attribute, the embedded example is current, and all
three are committed.
