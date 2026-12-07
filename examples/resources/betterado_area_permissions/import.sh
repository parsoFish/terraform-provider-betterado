# Import by "<project ID>/<principal descriptor>" for the project's root area, or
# "<project ID>/<area path>/<principal descriptor>" for a nested area. Every
# permission the ACE sets (allow or deny) is adopted into `permissions`.
terraform import betterado_area_permissions.example 00000000-0000-0000-0000-000000000000/vssgp.Uy0xLTktMTIzNDU2
terraform import betterado_area_permissions.nested 00000000-0000-0000-0000-000000000000/TeamA/Sub/vssgp.Uy0xLTktMTIzNDU2
