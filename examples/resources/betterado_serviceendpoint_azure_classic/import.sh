# Import by "<project ID or name>/<service endpoint ID>".
# The service never returns the password or the certificate: a configuration
# that sets one shows it as a change on the first plan after import.
terraform import betterado_serviceendpoint_azure_classic.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
