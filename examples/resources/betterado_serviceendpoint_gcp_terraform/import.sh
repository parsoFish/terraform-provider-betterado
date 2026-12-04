# Import by "<project ID or name>/<service endpoint ID>". The private key is
# never returned by the API; the first plan after import shows it as a change
# until the configuration's value is applied.
terraform import betterado_serviceendpoint_gcp_terraform.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
