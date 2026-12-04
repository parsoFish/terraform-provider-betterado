# Import a subscription by its ID. The secret inputs are never returned by the service,
# so they are null after the import and the next plan sets them from the configuration.
terraform import betterado_servicehook_azure_service_bus_service_bus_notification_hub_send.example 00000000-0000-0000-0000-000000000000
