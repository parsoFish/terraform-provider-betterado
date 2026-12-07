# Import by "<project ID or name>/<service endpoint ID>". Credentials are never
# returned by the API; the first plan after import shows the write-only values
# as a change unless they match the configuration.
terraform import betterado_serviceendpoint_runpipeline.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
