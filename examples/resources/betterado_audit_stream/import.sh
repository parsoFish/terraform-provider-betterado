# Import by the integer stream ID. The service masks secret consumer_inputs and
# never returns days_to_backfill, so set them in the configuration.
terraform import betterado_audit_stream.splunk 1
