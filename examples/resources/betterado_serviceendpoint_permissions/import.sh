# Import by "<ACL token>/<principal descriptor>". The token is the project
# (endpoints/<project ID>) or service endpoint (endpoints/<project ID>/<service
# endpoint ID>) token the permissions are set on. Every permission the ACE sets
# (allow or deny) is adopted into `permissions`.
terraform import betterado_serviceendpoint_permissions.example endpoints/00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001/vssgp.Uy0xLTktMTIzNDU2
