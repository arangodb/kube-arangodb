# Security Policy

`kube-arangodb` is the ArangoDB Kubernetes Operator. It ships the container images
`arangodb/kube-arangodb` and `arangodb/kube-arangodb-enterprise` on Docker Hub, each
with a `-ubi` variant and each a multi-arch index for amd64 and arm64, and the Helm
charts that customers install into their own clusters.

## Reporting a vulnerability

Please report it privately, through GitHub private vulnerability reporting on this
repository (Security tab, "Report a vulnerability") or by email to
[security@arango.ai](mailto:security@arango.ai), and do not open a public issue.
The [ArangoDB security policy](https://github.com/arangodb/.github/blob/main/SECURITY.md)
covers this repository. It sets the response targets (acknowledgement within 3
business days, an initial assessment within 10 business days, and coordinated
disclosure within 90 days or when the fix ships, whichever comes first), the scope
and the safe harbour.

## Scope

| Surface | Covered by |
| --- | --- |
| Dependency graph (`go.mod`, `go.sum`) | `dependency-cve-scan`, `check-vulncheck`, `nightly-dependency-report`, `vulncheck-nightly` |
| Operator image, Ubuntu 24.04 base | `image-cve-scan` and `image-cve-scan-arm64` on the dev image this pipeline builds, `image-cve-scan-nightly` and `image-cve-scan-arm64-nightly` on the released enterprise image |
| Operator image, UBI9 base | `image-cve-scan-ubi` and `image-cve-scan-ubi-arm64` on the dev image, `image-cve-scan-ubi-nightly` and `image-cve-scan-ubi-arm64-nightly` on the released enterprise image |
| The released community image, `arangodb/kube-arangodb` | the nightly enterprise image jobs, as long as both tags have the same digest, see Known gaps 10 |
| First-party Go code (`pkg/`, `cmd/`, `integrations/`, `internal/`) | `sast-scan`, `sast-scan-diff` |
| Helm charts and Kubernetes manifests | `misconfig-scan`, and `helm lint` in `check-generated` |
| Dockerfiles | `misconfig-scan`, including the blocking credential guard |
| Committed secrets | `secret-scan`, plus GitHub secret scanning and push protection |
| The push of the released images to Docker Hub | outside this pipeline, see Known gaps 6 |

## What is scanned automatically

The scans run on in-house orbs, which float on `@1` (`arangodb/trivy-scan` since
2026-11-05, `arangodb/semgrep-scan` and `arangodb/supply-chain` since this change),
so an orb fix applies here without a bump PR. CircleCI's own orbs, `circleci/aws-cli`
and `circleci/slack`, stay on exact versions, because a float resolves at
config-compile time and `aws-cli` runs in the jobs that sign and publish the images.

| Job | What it scans | Verdict |
| --- | --- | --- |
| `dependency-cve-scan` | `trivy fs` over the module graph, gate band fixable CRITICAL,HIGH, report band all severities | blocking |
| `image-cve-scan`, `image-cve-scan-arm64`, `image-cve-scan-ubi`, `image-cve-scan-ubi-arm64` | `trivy image` over the dev images this pipeline builds, one job per image and arch | warn-only |
| `check-vulncheck` | govulncheck through `make vulncheck-optional`, on pull requests (#2295) | warn-only |
| `secret-scan` | `trivy fs` secret scanner with `testdata/` in scope, CRITICAL to LOW | report-only |
| `misconfig-scan` | `trivy fs` misconfiguration scanner over charts, manifests and Dockerfiles | report-only, except the Dockerfile credential guard in the same job, which blocks |
| `sast-scan` | Semgrep CE over the whole checkout, `p/default` plus the org rules | report-only |
| `sast-scan-diff` | Semgrep CE on the changes against `master` | blocking at WARNING |
| `disposition-check` | dates and windows of every suppression, and `.semgrepignore` growth | blocking |
| `required-checks-drift` | `.github/required-checks.txt` against the live protection | warn-only, and unverified, see Known gaps 2 |

The `promote-qa` jobs wait for `completed`, which requires every job above, so the
blocking jobs also hold back promotion of `master` commits and preview tags.

The nightly workflow (Known gaps 1) runs these jobs. None of them blocks a merge or
a release.

| Job | What it scans |
| --- | --- |
| `nightly-self-test` | a digest-pinned vulnerable image, and fails if the scanner comes back clean |
| `nightly-dependency-report` | the module graph at all severities with unfixed findings and licences, with KEV correlation |
| `image-cve-scan-nightly`, `image-cve-scan-arm64-nightly`, `image-cve-scan-ubi-nightly`, `image-cve-scan-ubi-arm64-nightly` | the released enterprise images on Docker Hub, unfixed findings included, with KEV correlation |
| `disposition-check-nightly`, `sast-report-nightly`, `vulncheck-nightly`, `misconfig-report-nightly` | the pull-request scans again, so new advisories, rules, checks and expiry dates reach an unchanged tree |

Trivy applies `--severity` at scan time, so the jobs set `report-severity` to keep
MEDIUM, LOW and UNKNOWN findings in the JSON, the table, the JUnit report and the
SBOM, apart from the gate band.

## The two-tier gate policy

1. Gates block on fixable CRITICAL and HIGH only. UNKNOWN stays in the report,
   because in Go advisory data it means no CVSS score was assigned.
2. Dev-only and test-only dependencies are reported, never gated. A Go module graph
   has no dev-only group, so nothing here falls in that class.
3. MEDIUM, LOW, licence and misconfiguration findings are visibility tiers. They are
   patched on the SLA below and do not block a merge.
4. `disposition-check` is blocking, because an undated or expired suppression would
   otherwise weaken every other gate without anything turning red.

## Enforcement status of the scanning tiers

Every non-blocking tier has a written flip criterion.

- **`dependency-cve-scan`** blocks on fixable CRITICAL,HIGH. Making it a required
  context on `master` is an admin step.
- **The image tiers** stay warn-only, as #2132 merged them. Their flip criterion is
  a dev build that clears fixable base-image findings by itself. That has held since
  #2295 dropped `BUILD_SKIP_UPDATE=true` from the dev image builds, so the
  Dockerfiles' `apt-get upgrade` and `microdnf update` steps run. The OS packages of
  all four dev images had no fixable CRITICAL or HIGH finding on 2026-12-24. Flipping
  them is the repository owners' call. The nightly rescans of the released images stay
  report-only, because only a release changes what customers pull.
- **govulncheck** runs on pull requests in `check-vulncheck` (#2295), which feeds
  `check-code`, and once a night in `vulncheck-nightly`. Both use the Makefile's
  `vulncheck-optional` target, whose leading `-` makes `make` ignore the exit status.
  That also hid a load failure. govulncheck could not type-check the go1.27.5
  standard library under the runner image's older go, and the job still passed. The
  Makefile targets now put the `GOROOT` of the go.mod toolchain first on `PATH`. On
  this branch govulncheck v1.11.0 finds no reachable vulnerability. It matches one
  advisory at package level (`GO-2026-7002` in `keystore-go`, no fix) and two at
  module level (`GO-2022-0646` and `GO-2022-0635` in the `aws-sdk-go` S3 crypto
  client, no fix), and the code calls none of them. The flip is `vulncheck` instead
  of `vulncheck-optional` in both jobs. `check-vulncheck` already feeds `check-code`,
  so that needs no new required context. It is the repository owners' call.
- **`secret-scan`** is report-only because turning off trivy's built-in `tests`
  allow-rule surfaced nine HIGH `private-key` findings in two captured agency dumps,
  `pkg/deployment/agency/state/testdata/sync.source.json` (one EC key, three times)
  and `sync.target.json` (two EC keys, three times each). Redacting them, or
  rotating them with a dated acceptance, is the owning team's call. It flips once
  they are dispositioned.
- **`sast-scan`** is `fail-on-severity: NONE` because the full scan holds ten
  pre-existing ERROR findings: three `jwt-go-none-algorithm` in `pkg/util/token`,
  three `missing-unlock-before-return` in `integrations/storage/v1/shared/s3`, two
  `dangerous-exec-command` in `pkg/debug_package` and `cmd/lifecycle_post_start.go`,
  one generic-secret match in `docs/platform.sso.openid.md` and one
  `missing-user-entrypoint` in `Dockerfile`. It flips when their owners clear them or
  give them dated inline dispositions. New code does not wait for that, because
  `sast-scan-diff` gates it at WARNING.

## Accepted-risk dispositions

There is no `.trivyignore`, `.trivyignore.yaml`, waivers file or inline `nosemgrep`
comment in this repository, so the open findings above are reported, not waived.
`disposition-check` still names the three ignorefile paths and checks the tracked
source and doc files for inline suppressions, so one added without a date fails the
build.

Rules for a new disposition:

- An inline SAST suppression reads
  `nosemgrep: <rule-id> -- reason -- review by: YYYY-MM-DD` after the comment
  marker. The date is required and enforced.
- A CVE or GHSA disposition also needs `severity:` and `detected:`, and its review
  date must fall inside that severity's window.
- The first accepted risk that has to be subtracted at gate time brings
  `.circleci/security-waivers.yaml` with a `validate-waivers` step, and the
  `emit-vex` step that publishes the waiver set as OpenVEX. The file is absent until
  then, because `validate-waivers` fails on a missing or empty waivers file.
- Allow-rules in `.circleci/trivy-secret.yaml` carry a review date too, checked by
  the same job.

## Remediation SLAs

Windows run from detection.

| Severity | Window |
| --- | --- |
| CRITICAL | 30 days |
| HIGH | 30 days |
| MEDIUM | 90 days |
| LOW | 180 days |
| On the CISA KEV catalogue | the CISA due date, and no more than 14 days from detection |

`disposition-check` enforces the four severity windows through the `poam-windows`
parameter in `.circleci/config.yml`, and rejects any review-by date more than 366
days out. Nothing in this pipeline enforces the KEV row.

## Branch protection and required status checks

`master` has classic branch protection: one approving review, code owner review,
signed commits, strict status checks, and one required status check,
`ci/circleci: check-code`. Two ruleset rules also reach the branch, an enterprise
deletion rule and an organization non-fast-forward rule, and neither can carry
status checks.

`.github/required-checks.txt` lists the contexts this repository expects.
`required-checks-drift` compares it with the live protection on every push, but
only when a `GITHUB_TOKEN` is in the job environment. No context supplies one today,
so the job prints the list and reports the comparison as unverified.

The workflow entries behind the listed contexts have explicit names, so the context
strings stay put when the workflow changes. Adding the gate contexts to the
protection is a repository-admin action, and `required-checks-drift` stays
warn-only until then.

## Artifact signing and provenance

Since #2288 to #2290 this pipeline signs every image it builds with the dev key. It
promotes an image by digest from dev to qa and on to prd only if the previous stage's
key signed it, signs it with each stage's key, and pushes the qa and prd images with
their signatures to `public.ecr.aws/arangodb-ci`. 1.4.9 is the first release in the
public prd repository.

The charts and the README point to Docker Hub. The 1.4.9 images there have the same
digests as the prd images, but they are pushed outside this pipeline and Docker Hub
holds no cosign signature for them. No SLSA level is claimed.

## Known gaps

1. **The nightly tier does not run until a schedule exists.** The `nightly` pipeline
   parameter selects it, and this project has no Scheduled Pipeline. Creating one is
   an owner action and needs no config change:

   ```
   curl -X POST https://circleci.com/api/v2/project/gh/arangodb/kube-arangodb/schedule \
     -H "Circle-Token: $TOKEN" -H "Content-Type: application/json" \
     -d '{"name":"nightly-security-rescan","description":"Nightly CVE, SAST and disposition rescan","attribution-actor":"system","parameters":{"branch":"master","nightly":true},"timetable":{"per-hour":1,"hours-of-day":[3],"days-of-week":["MON","TUE","WED","THU","FRI","SAT","SUN"]}}'
   ```

   `nightly: true` runs the `nightly` workflow and skips `pipeline`. A legacy
   `triggers: schedule` block cannot set pipeline parameters, so it cannot select
   the nightly workflow.
2. **Drift detection is wired but unverified.** `required-checks-drift` needs a
   read-only `GITHUB_TOKEN` with administration read access, and no CircleCI context
   gives it one. The job prints the committed list and reports
   `drift is UNVERIFIED on this run` instead of claiming a match it cannot see.
   Creating the context is an owner action, and attaching it is one line.
3. **Evidence lives in CircleCI artifacts.** Durable export and Dependency-Track
   ingestion are not wired, so scan evidence expires with CircleCI's artifact
   retention.
4. **Chart lint is not a gate of its own.** `make ci-check` in `check-generated`
   runs `helm lint` over every chart (#2156), without `--strict`, so
   `trivy-scan/helm-lint` is not added. `misconfig-scan` reads all seven charts.
5. **SAST runs with `strict: false`.** Semgrep records over 300 analysis errors on
   this branch, 217 of them because `chart/*/templates/*.yaml` are Go templates
   rather than YAML and 79 in the generated clientset under `pkg/generated`. With
   `strict: true` every SAST job would fail on that. The orb prints the error count
   and types on every run, and `misconfig-scan` covers the chart templates.
6. **The push to Docker Hub is not gated here.** This pipeline's release path (#2289
   to #2294) waits for these gates, since a preview tag runs the full pipeline and
   `promote-qa` requires `completed`. The push to Docker Hub happens outside it, and
   nothing here checks that Docker Hub gets the promoted digest. A released image does
   not change, so the nightly can report findings that `master` has already fixed
   until the next release.
7. **The nightly image tag comes from `VERSION`.** Between a `VERSION` bump and the
   matching Docker Hub publish, the tag does not exist and the nightly image jobs
   fail on a missing image rather than on a finding. This behaviour comes from #2132.
   `latest` is no alternative, because `kube-arangodb-enterprise:latest` is several
   releases stale and `latest-ubi` does not exist.
8. **The CircleCI Go executor image is behind the module's toolchain.** It is
   `framework/runner:v0.2.49`, and `go.mod` declares `toolchain go1.27.5`. The go
   command switches to the declared toolchain by itself (the operator binary in the
   dev image reports stdlib v1.27.5), so each job downloads it. Bumping the image is
   an owner action outside this repository.
9. **No OpenVEX document is published.** It is generated from the waiver set, and
   there is no accepted risk to make a statement about. It lands with the first one.
10. **The released community image has no scan of its own.** The nightly image jobs scan
    both halves of the released `arangodb/kube-arangodb-enterprise` images. In 1.4.9 the
    community tags, which the `kube-arangodb` chart uses by default, have the same
    digests, so the result covers both. In 1.4.8 they still differed, and nothing here
    checks that they stay the same.

### Tooling and cost

Trivy (Apache-2.0) and Semgrep Community Edition (LGPL-2.1) are free, and the orbs
that wrap them are in-house. The SARIF output stays a job artifact. GitHub code
scanning would take it at no cost on this public repository, and nothing uploads it
yet.

## Pinned components

| Component | Pin | Notes |
| --- | --- | --- |
| `arangodb/trivy-scan` | `@1`, 1.9.0 today | carries the Trivy pin (v0.77.0), `disposition-check`, `dockerfile-credential-guard` and `kev-epss-check` |
| `arangodb/semgrep-scan` | `@1`, 1.0.1 today | carries the Semgrep pin (1.168.0) and the org rules |
| `arangodb/supply-chain` | `@1`, 1.0.0 today | SBOM validation (`validate-sbom`) only |
| `circleci/slack` | 4.1.4 | what `@4.1` resolves to, no job uses it yet |
| `circleci/aws-cli` | 5.1.4 | what `@5.1` resolves to |
| `golang.org/x/vuln` (govulncheck) | v1.11.0, `GOVULNCHECK_VERSION` in the Makefile | pinned by tag. golang/vuln stopped publishing GitHub Releases at v1.1.4 but kept tagging, so a "latest release" lookup reports v1.1.4. |
| Positive-control fixture | `python:3.9-slim@sha256:2d97f6910b16bd338d3060f261f53f144965f755599aab1acda1e13cf1731b1b` | digest-pinned so the control cannot drift |

Last reviewed: 2026-12-24.
