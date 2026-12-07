# Import by "<ACL token>/<principal descriptor>". The token is the project
# (repoV2/<project ID>), repository (repoV2/<project ID>/<repository ID>) or
# branch (repoV2/<project ID>/<repository ID>/refs/heads/<encoded branch>) token
# the permissions are set on. Every permission the ACE sets (allow or deny) is
# adopted into `permissions`.
terraform import betterado_git_permissions.example repoV2/00000000-0000-0000-0000-000000000000/00000000-0000-0000-0000-000000000001/vssgp.Uy0xLTktMTIzNDU2
