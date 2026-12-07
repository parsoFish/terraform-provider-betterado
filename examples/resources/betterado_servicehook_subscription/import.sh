# Import a subscription by its ID. Every input the service returns is read into
# publisher_inputs and consumer_inputs; secret inputs are not returned and must
# be set in sensitive_consumer_inputs.
terraform import betterado_servicehook_subscription.run_completed 00000000-0000-0000-0000-000000000000
