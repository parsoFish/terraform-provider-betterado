# Import by "<project ID or name>/<service endpoint ID>". The private key (private_key) is never returned by the API:
# the first plan after import shows each write-only value as a change unless it matches the configuration.
terraform import betterado_serviceendpoint_oci_terraform.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
