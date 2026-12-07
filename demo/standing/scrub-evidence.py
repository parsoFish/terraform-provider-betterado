#!/usr/bin/env python3
"""Scrub captured API evidence so nothing specific to a person or an organisation is committed.

Reads one JSON document on stdin, writes the scrubbed document on stdout, and exits
non-zero (message on stderr, nothing on stdout) when the input is not usable JSON.

Rules, applied recursively through objects and lists:
  * an identity object becomes {"displayName": "<redacted>"}. An object is an identity when it
    carries `uniqueName`, `descriptor` or `imageUrl`, or when it carries `displayName` and `id` and
    nothing beyond the identity envelope (so a task step with a `displayName` is not one);
  * every `_links` object is removed;
  * a `url` key whose string value points at the service is removed;
  * in every string, the organisation segment of the service hosts is replaced by `example-org`
    (dev.azure.com, vsrm.dev.azure.com, <org>.visualstudio.com, <org>.vsrm.visualstudio.com and the
    identity host <region>.vssps.visualstudio.com);
  * every e-mail address in a string value or an object key is replaced by `<redacted>`.

The functions are pure: they return new structures and never modify their input.
"""

import json
import re
import sys
from urllib.parse import urlsplit

REDACTED = "<redacted>"
ORG_PLACEHOLDER = "example-org"
IDENTITY_REPLACEMENT_KEY = "displayName"

# Keys that mark an object as an identity on their own.
IDENTITY_MARKER_KEYS = frozenset({"uniqueName", "descriptor", "imageUrl"})
# The keys an identity carrying only `displayName` and `id` may also have.
IDENTITY_ENVELOPE_KEYS = frozenset(
    {"displayName", "id", "url", "_links", "isContainer", "isDeletedInOrigin", "profileUrl", "directoryAlias", "inactive"}
)

LINKS_KEY = "_links"
URL_KEY = "url"

_EMAIL = re.compile(r"[A-Za-z0-9._%+'-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}")
_ORG_IN_PATH = re.compile(r"(https://(?:vsrm\.)?dev\.azure\.com/)[^/\s\"'?#]+", re.IGNORECASE)
_ORG_IN_PATH_VSSPS = re.compile(r"(https://[^/\s\"'.]+\.vssps\.visualstudio\.com/)[^/\s\"'?#]+", re.IGNORECASE)
_ORG_IN_HOST = re.compile(r"https://[^/\s\"'.]+(\.(?:vsrm\.)?visualstudio\.com)(?![A-Za-z0-9.-])", re.IGNORECASE)

_SERVICE_HOSTS = ("dev.azure.com", "visualstudio.com")


def is_identity(obj):
    """True when a dict has the shape of an identity reference."""
    if not isinstance(obj, dict):
        return False
    keys = set(obj)
    if keys & IDENTITY_MARKER_KEYS:
        return True
    return {"displayName", "id"} <= keys and keys <= IDENTITY_ENVELOPE_KEYS


def points_at_service(value):
    """True when a string is a URL whose host is an Azure DevOps service host."""
    if not isinstance(value, str):
        return False
    try:
        host = (urlsplit(value).hostname or "").lower()
    except ValueError:
        return False
    return any(host == h or host.endswith("." + h) for h in _SERVICE_HOSTS)


def scrub_string(text):
    """Return text with service organisation segments and e-mail addresses replaced."""
    text = _ORG_IN_PATH.sub(lambda m: m.group(1) + ORG_PLACEHOLDER, text)
    text = _ORG_IN_PATH_VSSPS.sub(lambda m: m.group(1) + ORG_PLACEHOLDER, text)
    text = _ORG_IN_HOST.sub(lambda m: "https://" + ORG_PLACEHOLDER + m.group(1), text)
    return _EMAIL.sub(REDACTED, text)


def scrub(value):
    """Return a scrubbed copy of a parsed JSON value."""
    if isinstance(value, dict):
        if is_identity(value):
            return {IDENTITY_REPLACEMENT_KEY: REDACTED}
        return {
            scrub_string(key): scrub(item)
            for key, item in value.items()
            if key != LINKS_KEY and not (key == URL_KEY and points_at_service(item))
        }
    if isinstance(value, list):
        return [scrub(item) for item in value]
    if isinstance(value, str):
        return scrub_string(value)
    return value


def main(stdin=None, stdout=None, stderr=None):
    stdin = stdin if stdin is not None else sys.stdin
    stdout = stdout if stdout is not None else sys.stdout
    stderr = stderr if stderr is not None else sys.stderr
    raw = stdin.read()
    if not raw.strip():
        stderr.write("scrub-evidence: empty input, expected one JSON document\n")
        return 1
    try:
        document = json.loads(raw)
    except json.JSONDecodeError as err:
        # Position only: the message must not repeat the input, which may hold the data being scrubbed.
        stderr.write(f"scrub-evidence: input is not valid JSON (line {err.lineno}, column {err.colno})\n")
        return 1
    stdout.write(json.dumps(scrub(document), indent=2, ensure_ascii=False) + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
