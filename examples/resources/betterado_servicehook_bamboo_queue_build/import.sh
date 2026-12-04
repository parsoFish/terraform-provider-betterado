# Import a subscription by its ID. The password is never returned by the
# service: it is null after an import, so set it in the configuration.
terraform import betterado_servicehook_bamboo_queue_build.on_push 00000000-0000-0000-0000-000000000000
