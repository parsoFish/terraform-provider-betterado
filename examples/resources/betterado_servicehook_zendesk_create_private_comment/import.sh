# Import a subscription by its ID. The API token is never returned by the service,
# so it is null after the import and the next plan sets it from the configuration.
terraform import betterado_servicehook_zendesk_create_private_comment.example 00000000-0000-0000-0000-000000000000
