# Import by "<ACL token>/<principal descriptor>". The token is
# "<project ID>/<build definition ID>", or "<project ID>/<folder>/<build definition ID>"
# for a pipeline in a folder (folders separated by "/"). Every permission the ACE
# sets (allow or deny) is adopted into `permissions`.
terraform import betterado_build_definition_permissions.example 00000000-0000-0000-0000-000000000000/12/vssgp.Uy0xLTktMTIzNDU2
