# Import a subscription by its ID. The user token is never returned by the service,
# so it is null after the import and the next plan sets it from the configuration.
terraform import betterado_servicehook_trello_create_card.example 00000000-0000-0000-0000-000000000000
