# Import by "<project ID or name>/<service endpoint ID>". Secrets are never
# returned by the API, so the password and the token are empty after an import
# and the first plan shows them as a change unless they match the configuration.
terraform import betterado_serviceendpoint_python_download.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
