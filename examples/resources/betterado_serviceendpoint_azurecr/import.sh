# Import by "<project ID or name>/<service endpoint ID>". The service never returns
# the service principal key, certificate or access token: a configuration with a
# credentials block shows it as a change on the first plan after import.
terraform import betterado_serviceendpoint_azurecr.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
