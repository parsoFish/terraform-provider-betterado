# Import by "<project ID or name>/<service endpoint ID>". The token and the
# password are never returned by the API; the first plan after import shows the
# authentication block as a change, and the next apply writes it.
terraform import betterado_serviceendpoint_jfrog_distribution_v2.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
