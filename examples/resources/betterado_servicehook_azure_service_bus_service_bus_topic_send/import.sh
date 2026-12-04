# Import a subscription by its ID. The connection string is never returned by
# the service: it is null after an import, so set it in the configuration.
terraform import betterado_servicehook_azure_service_bus_service_bus_topic_send.pipeline_runs 00000000-0000-0000-0000-000000000000
