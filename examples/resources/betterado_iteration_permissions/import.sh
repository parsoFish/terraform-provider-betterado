# Import by "<project ID>/<principal descriptor>" for the project's root iteration, or
# "<project ID>/<iteration path>/<principal descriptor>" for a nested iteration. Every
# permission the ACE sets (allow or deny) is adopted into `permissions`.
terraform import betterado_iteration_permissions.example 00000000-0000-0000-0000-000000000000/vssgp.Uy0xLTktMTIzNDU2
terraform import betterado_iteration_permissions.nested 00000000-0000-0000-0000-000000000000/Release1/Sprint1/vssgp.Uy0xLTktMTIzNDU2
