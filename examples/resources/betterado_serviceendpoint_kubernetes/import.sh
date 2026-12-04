# Import by "<project ID or name>/<service endpoint ID>". Secrets (kube_config,
# token, ca_cert, spn_key, azure_access_token) are never returned by the API;
# the first plan after import shows them as changes unless they match the
# configuration.
terraform import betterado_serviceendpoint_kubernetes.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
