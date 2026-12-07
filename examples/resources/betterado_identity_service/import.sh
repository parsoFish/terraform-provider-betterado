# The import id is the identity id (a UUID). The identity record does not return the
# creation arguments, so set display_name, identifier and identity_type in the configuration:
# the first apply after the import records them without calling the service.
terraform import betterado_identity_service.example 00000000-0000-0000-0000-000000000000
