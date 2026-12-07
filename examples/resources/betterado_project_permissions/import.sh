# The id is "<project token>/<principal>": the project's ACL token followed by the
# subject descriptor of the group or user. The token holds slashes; the principal is
# what follows the last one. Every permission the entry sets is imported.
terraform import betterado_project_permissions.example '$PROJECT:vstfs:///Classification/TeamProject/00000000-0000-0000-0000-000000000000/vssgp.Uy0xLTktMTIzNDU2'
