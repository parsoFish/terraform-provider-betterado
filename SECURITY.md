# Security Policy

## Supported versions

Only the latest release of `betterado` receives security fixes.

## Reporting a vulnerability

Report privately, not in a public issue: open the repository's **Security** tab, choose
**Report a vulnerability** (GitHub private vulnerability reporting), and include a description, the
affected resource or data source, and steps to reproduce. Reports are acknowledged once triaged; please
allow reasonable time for a fix before any public disclosure.

## Scope

`betterado` authenticates to the Azure DevOps REST API with a personal access token, a service principal,
OIDC or a managed identity. Report issues in the provider here. Vulnerabilities in Azure DevOps itself
belong with the [Microsoft Security Response Center](https://msrc.microsoft.com/), not this repository.
