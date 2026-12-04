# Import by "<project ID or name>/<service endpoint ID>". Secrets are never
# returned by the API; the first plan after import shows the write-only
# api_token (or password) as a change unless it matches the configuration.
terraform import betterado_serviceendpoint_bitbucket.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
