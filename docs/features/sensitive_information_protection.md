---
layout: page
title: Sensitive Information Protection
parent: List of all features
nav_order: 13
grand_parent: Resources
---

# Sensitive Information Protection

## Feature Description

Changes how the operator emits per-shard deployment metrics derived from the agency cache: with the feature enabled, database and collection are reported by their human-readable names, while with it disabled the operator substitutes internal IDs / `UNKNOWN` placeholders so that real database and collection names are not exposed in metrics and logs.

**Why:** Database and collection names can themselves be sensitive, and exporting them into metrics/log pipelines may leak information to systems and people who should not see it.

**Benefits:** Prevents sensitive database/collection names from appearing in exported metrics and logs, reducing the risk of information disclosure through observability tooling. Disabled by default.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | No |
| Feature flag | `--deployment.feature.sensitive-information-protection` |
