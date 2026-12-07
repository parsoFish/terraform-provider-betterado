# Import by "<ACL token>/<principal descriptor>". The token is the project ID for
# the root folder, or "<project ID>/<folder path with forward slashes>" for a
# folder (project 00000000-..., folder \Team\Nightly below). Every permission the
# ACE sets (allow or deny) is adopted into `permissions`.
terraform import betterado_build_folder_permissions.example 00000000-0000-0000-0000-000000000000/Team/Nightly/vssgp.Uy0xLTktMTIzNDU2
