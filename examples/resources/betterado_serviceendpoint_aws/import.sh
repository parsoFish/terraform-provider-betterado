# Import by "<project ID or name>/<service endpoint ID>". The secret access key
# and session token are never returned by the API; the first plan after import
# shows them as a change unless they match the configuration.
terraform import betterado_serviceendpoint_aws.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
