# Permissions are imported using the <namespace_id>/<token>/<principal> format, where
# the principal is the subject descriptor. The token contains slashes: it is everything
# between the first and the last one. Every permission the principal has allowed or
# denied on the token is adopted into the `permissions` map.
terraform import betterado_security_permissions.example 52d39943-cb85-4d7f-8fa8-c6baac873819/'$PROJECT:vstfs:///Classification/TeamProject/00000000-0000-0000-0000-000000000000'/vssgp.Uy0xLTktMTU1MTM3NDI0NS0w
