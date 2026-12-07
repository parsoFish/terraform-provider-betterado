# Import by "<ACL token>/<principal descriptor>". The token is PublisherSecurity
# (organisation-wide) or PublisherSecurity/<project ID> (one project). Every
# permission the ACE sets (allow or deny) is adopted into `permissions`.
terraform import betterado_servicehook_permissions.example PublisherSecurity/00000000-0000-0000-0000-000000000000/vssgp.Uy0xLTktMTIzNDU2
