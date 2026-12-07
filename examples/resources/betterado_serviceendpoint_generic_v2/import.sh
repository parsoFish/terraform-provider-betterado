# Import by "<project ID or name>/<service endpoint ID>". Secrets are never
# returned by the API: the first plan after import shows the secret
# authorization parameters (a password, a token) as a change unless the
# configuration matches what the service holds.
terraform import betterado_serviceendpoint_generic_v2.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
