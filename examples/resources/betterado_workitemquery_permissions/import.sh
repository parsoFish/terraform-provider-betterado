# Import by "<project ID>/<principal descriptor>" for the project's query root, or by
# "<project ID>/<folder path>/<principal descriptor>" for a folder below Shared Queries.
# Every permission the entry sets (allow or deny) is adopted into `permissions`,
# in lower case.
terraform import betterado_workitemquery_permissions.example 00000000-0000-0000-0000-000000000000/vssgp.Uy0xLTktMTIzNDU2
terraform import betterado_workitemquery_permissions.folder 00000000-0000-0000-0000-000000000000/Team/Reports/vssgp.Uy0xLTktMTIzNDU2

# The resource ID ("<ACL token>/<principal descriptor>") works too; this is the only
# way to import the permissions on Shared Queries itself.
terraform import betterado_workitemquery_permissions.shared '$/00000000-0000-0000-0000-000000000000/11111111-1111-1111-1111-111111111111/vssgp.Uy0xLTktMTIzNDU2'
