# Import a secure file by "<project id>/<secure file id>". The service never
# returns the content: set content_base64 in the configuration afterwards and the
# next apply adopts it without uploading.
terraform import betterado_secure_file.signing_certificate 00000000-0000-0000-0000-000000000000/11111111-1111-1111-1111-111111111111
