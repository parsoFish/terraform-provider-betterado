# Import by "<project ID or name>/<service endpoint ID>". The token is never
# returned by the API, so the first plan after import shows it as a change
# unless it matches the configuration.
terraform import betterado_serviceendpoint_github.pat_example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
