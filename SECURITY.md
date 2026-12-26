# Security Policy

## Reporting a vulnerability

Please report it privately, through GitHub private vulnerability reporting on this
repository (Security tab, "Report a vulnerability") or by email to
[security@arango.ai](mailto:security@arango.ai). Please do not open a public issue or
pull request for it.

The [ArangoDB security policy](https://github.com/arangodb/.github/blob/main/SECURITY.md)
covers this repository. It has the response times, the scope and the safe harbour.

## Supported versions

Security fixes ship in the next operator release from `master`. Older releases do not
get separate patches, so please run the
[latest release](https://github.com/arangodb/kube-arangodb/releases/latest).

ArangoDB server versions follow the
[support and end-of-life policy](https://arango.ai/arangodb-product-support-end-of-life-announcements/).

## What is scanned

CI scans pull requests and `master`.

| What | How |
| --- | --- |
| Go dependencies | Trivy, and govulncheck on pull requests |
| Operator images, default and UBI, amd64 and arm64 | Trivy |
| Changes in a pull request | Semgrep |
| Committed secrets | Trivy, and GitHub secret scanning with push protection |
| Dockerfiles | a check for build credentials in the final stage |
