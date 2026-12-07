# Import by "<project ID or name>/<service endpoint ID>". Secrets are never
# returned by the API; the first plan after import shows the write-only
# service principal key (or certificate, publish profile, access token) as a
# change unless it matches the configuration.
terraform import betterado_serviceendpoint_azurerm.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
