# Import by "<project ID or name>/<service endpoint ID>". The token and the
# basic-auth credentials are never returned by the API; the first plan after
# import shows the authentication block as a change until it is applied.
terraform import betterado_serviceendpoint_argocd.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
