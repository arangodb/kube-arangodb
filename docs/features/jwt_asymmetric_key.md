---
layout: page
title: JWT Asymmetric Key
parent: List of all features
nav_order: 10
grand_parent: Resources
---

# JWT Asymmetric Key

## Feature Description

When enabled (`--deployment.feature.jwt-asymmetric-key`, requires ArangoDB `>= 3.12.8` and only takes effect when the running arangod image supports it), the operator generates an asymmetric ECDSA key for the deployment's JWT token secret instead of a symmetric shared secret: `createTokenSecret` calls `GenerateECDSASecret()` when `IsFeatureImageSupported(JWTAsymmetricKey())` is true, otherwise falls back to the classic symmetric JWT secret (`pkg/deployment/resources/secrets.go`).

**Why:** A symmetric JWT secret must be shared by every party that verifies tokens, so any verifier can also mint tokens; asymmetric keys separate signing from verification.

**Benefits:** Uses public/private key JWT signing where supported, so token verifiers no longer need the signing secret, improving key separation and security; it degrades gracefully to symmetric secrets on older/unsupported images.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production (since 1.5.0) |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.jwt-asymmetric-key` |
