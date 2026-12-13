# Simple GitHub based CICD

This sample provisions the following infrastructure:

- AzDO project
- GitHub service connection that grants AzDO the ability to interact with GitHub through an OAuth
  configuration of the organization (`auth_oauth`); set `oauth_configuration_id` to its ID
- AzDO build definition that runs `azure-pipelines.yml` from a GitHub repository

Set `repo_id` to a repository of yours that holds the pipeline file. Builds are triggered by the trigger
block in that YAML pipeline. To authenticate the connection with a personal access token instead, use
`auth_personal` in `betterado_serviceendpoint_github`.
