# Azure DevOps based CICD with repository, service connections and group membership

This sample provisions the following infrastructure:

- AzDO project
- Group membership: a user entitlement added to an existing project group
- AzDO Git repository
- AzDO build definition that uses a variable group
- AzDO variable group
- AzureRM, Bitbucket and three Kubernetes service connections (one per authorization type), the Bitbucket
  one authorized for pipelines

All credentials in the sample are placeholders. Replace them, and the user e-mail address, before applying.
