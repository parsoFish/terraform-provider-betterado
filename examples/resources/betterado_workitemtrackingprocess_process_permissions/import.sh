# Import by "<ACL token>/<principal descriptor>". The token is $PROCESS:<process ID>:
# for a system process and $PROCESS:<parent process ID>:<process ID>: for a process
# that inherits from another. Every permission the ACE sets (allow or deny) is
# adopted into `permissions`.
terraform import betterado_workitemtrackingprocess_process_permissions.example '$PROCESS:00000000-0000-0000-0000-000000000000:/vssgp.Uy0xLTktMTIzNDU2'
