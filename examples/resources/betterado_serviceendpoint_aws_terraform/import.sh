# Import by "<project ID or name>/<service endpoint ID>".
# The service never returns the secret access key: a configuration that sets it
# shows it as a change on the first plan after import.
terraform import betterado_serviceendpoint_aws_terraform.example 00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001
