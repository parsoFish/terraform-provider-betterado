# Release definition permissions are imported using <project id>/<release definition id>/<principal descriptor>.
# Leave the release definition id out to import the permissions on the project's release definitions: <project id>/<principal descriptor>.
# Every permission the principal holds on the token, allow or deny, becomes a managed one.
terraform import betterado_release_definition_permissions.example 00000000-0000-0000-0000-000000000000/12/vssgp.Uy1xLTktMTU1MTM3NDI0NS0xMjQ0NTI3NDYxLTE0
