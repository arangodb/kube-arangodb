# Change Log

## [master](https://github.com/arangodb/kube-arangodb/tree/master) (N/A)
- (Feature) Start the leader election in the sidecar with the central services
- (Feature) Add the leader election with the lock in the Meta Store, which logs the changes of the leader and calls the registered handlers while the instance is the leader
- (Feature) Add the create option to the Set call of the Meta Store, which saves the object only if it does not exist yet
- (Feature) Add the encryption at rest for the objects of the Meta Store, with tokens and AWS KMS keys (not configurable yet, disabled by default), and refuse objects of the type meta.EncryptedStoreObject in the Meta Store, which only the encryption creates
- (Improvement) Share the list of the Kubernetes API types between the Helm clients and actions, and do not read the resources of the Helm releases during the reconciliation of the ArangoPlatformService and ArangoPlatformWorkflow, to reduce the number of requests to Kubernetes
- (Bugfix) Recreate the image ID Pod every 30 minutes until the image is identified, so a Pod which is stuck does not block the deployment
- (Feature) Keep the generation of the object in the revision of its Ready, ReleaseReady and DestinationValid conditions
- (Feature) Extend the standard logs of the authentication, permissions, data access, users, Helm releases and failing requests to Kubernetes and ArangoDB
- (Feature) Log the security events with the arango-security-event classifiers in the FIPS mode
- (Bugfix) Replace the connection of the integration sidecar to the central service when its health check fails or a call is not answered, so it does not stay on a Pod which is not ready, close the replaced connections, and report the central sidecar as not serving while its ArangoDB is not available
- (Feature) (RBAC) Behaviour change: let an explicit Deny in the policies of a role win across all user and group bindings of a subject, within the scope of the binding which carries it: existing Deny statements may now remove access granted by other bindings
- (Maintenance) Add a secret scan, a SAST scan of the changes, a Dockerfile credential check and a suppression date check to CI, block the promotion to qa on fixable CRITICAL and HIGH dependency CVEs, and run govulncheck on the go.mod toolchain
- (Bugfix) Keep UpToDate stable while only routine maintenance actions run
- (Bugfix) Hide secret data and helm values in the debug package
- (Bugfix) Rotate members when a native sidecar changes
- (Bugfix) Point the integration sidecar database client at the cluster JWT folder only from the authentication integration that mounts it, so in central mode it mints its token via CreateToken instead of failing on the unmounted folder
- (Feature) Remove the ArangoLocalStorage CRD, its storage.arangodb.com API and its operator: the --operator.storage flag and the local-storage.pass-reclaim-policy feature are deprecated and ignored, and the chart fails while operator.features.storage is set, since the provisioned PersistentVolumes are owned by their ArangoLocalStorage
- (Maintenance) Pass the Go and proto source lists of the license and style make targets through xargs, so they no longer fail with "Argument list too long" once the file list exceeds the 128 KiB argument limit
- (Maintenance) Print the ci-check diff without a pager so a mismatch in CI fails at once instead of hanging until the no-output timeout
- (Bugfix) Never show environment values as CLI flag defaults, so credentials such as the LicenseManager client ID and secret do not appear in the help or in the generated docs
- (Bugfix) Bind the ArangoPermissionToken spec.roles to the token user (they were never resolved into status.roles) and apply a changed scope (spec.roles[].scope, spec.scope) to the existing user role binding
- (Documentation) Document the feature flags missing from the feature table (and fix the Graceful Restart flag), list all CRDs, add the ArangoTask/ArangoClusterSynchronization references, the Scheduler resources page and the missing integration pages, and remove the docs of the removed ArangoDeploymentReplication and ArangoPlatformConnector
- (Feature) Promote ArangoProfile to scheduler.arangodb.com/v1 (storage version, Production ready) and deprecate ArangoProfile v1alpha1/v1beta1 and the v1beta1 ArangoSchedulerPod, ArangoSchedulerDeployment, ArangoSchedulerBatchJob and ArangoSchedulerCronJob
- (Feature) Promote ArangoRoute to networking.arangodb.com/v1 (storage version, Production ready) and deprecate ArangoRoute v1alpha1/v1beta1
- (Feature) Promote the ArangoPlatform API (ArangoPlatformChart, ArangoPlatformService, ArangoPlatformStorage, ArangoPlatformLink, ArangoPlatformWorkflow) to platform.arangodb.com/v1 (storage version, Production ready) and deprecate v1alpha1/v1beta1
- (Feature) Enable by default and promote to Production the hibernate, jwt-asymmetric-key, gateway-sidecar, central-services, rbac-enforced, native-sidecars, apply-profile-all-to-init-containers, rotate-on-profile-change and scheduler-v2-workflow features, and enable the operator chart webhooks by default
- (Documentation) Promote the upgrade-version-check-v2 feature to Production (still disabled by default)
- (Bugfix) Do not wait for the RBAC bootstrap on an unauthenticated deployment with the gateway sidecar enabled: RBAC does not apply without authentication and the sync could never succeed, so the deployment never became UpToDate/Ready
- (Bugfix) Expose native sidecar ports (init containers with the Always restart policy) on the member Services, so the gateway can reach the integration sidecar external endpoint (/_management) when native-sidecars is enabled
- (Bugfix) Do not add gateway members before a serving member runs the central services integration sidecar, so enabling the gateway on a running deployment rotates the serving members first instead of blocking on gateways that can not become ready
- (Maintenance) Fix CVE-2026-37236: bump grpc-gateway to 2.29.0 and ignore the X-HTTP-Method-Override header on the HTTP gateway listeners
- (Bugfix) With scheduler-v2-workflow enabled, make SchedulerV2 List select the ArangoPlatformWorkflows by the labels of the request, and Status read the workflow, instead of reading the Helm releases (the sidecar now needs the list verb on arangoplatformworkflows), fail the deprecated Install and Upgrade calls, which would bypass the workflow, and report a workflow without a release as pending install with the requested values, for which InstallV2 and UpgradeV2 wait if the wait option is set, and make Uninstall leave the workflows of other deployments, wait for the release to be uninstalled unless the wait option is false, and return the release, copy the labels of a discovered release to its workflow, and uninstall a discovered release with its workflow, and check the configuration of a workflow with a dry run in the ConfigurationValid condition, without which it is not installed or upgraded, reflect the install and the upgrade in the Installed condition, retry each of them every 15 seconds, uninstall a failed install and roll a failed upgrade back, keep the values of the deployed release in the status until an upgrade succeeds, do not take over a release which was not installed by the workflow or set in its status by the discovery, label the releases of the workflows as managed-by workflows, for which the discovery does not create a workflow, and make InstallV2 and UpgradeV2 return these errors and remove the workflow they created (the sidecar needs the get verb on arangoplatformcharts, as without the feature), take over a release a workflow installed if its status was not saved, do not change the workflow of another deployment or one which is being removed with InstallV2 and UpgradeV2, put the spec and the labels of a workflow back if its upgrade is refused, repeat the update of a workflow which was changed meanwhile, return the errors of Kubernetes with their gRPC codes, recover a release whose uninstall or rollback was interrupted, roll a failed upgrade back to the last deployed revision, leave a release which was replaced when its workflow is removed, do not copy the labels of Helm to a discovered workflow, disable a feature which is enabled by default in the sidecars if it is disabled in the operator, and handle the release of an ArangoPlatformService in the same way: check its configuration with a dry run (ConfigurationValid condition), reflect the install and the upgrade in the Installed condition and retry them every 15 seconds, uninstall a failed install and roll a failed upgrade back, keep the values of the deployed release in the status, label the release as managed-by services, recover a release whose uninstall or rollback was interrupted, and do not uninstall a release which is not managed by the platform

## [1.4.9](https://github.com/arangodb/kube-arangodb/tree/1.4.9) (2026-12-22)
- (Maintenance) Run each code check in its own CI job, in parallel, and install each tool through its own make target
- (Maintenance) Fix CVEs: bump Go to 1.27.5, klauspost/compress to 1.20.2 and OpenTelemetry to 1.47.0, and apply the base image package updates in every image build
- (Maintenance) Take the Go toolchain from the toolchain line of go.mod, in the Makefile and in every go command
- (Maintenance) Keep the Go build cache in S3 in CI with go-cache-plugin, running the Go jobs on the framework runner
- (Maintenance) Take the Go modules through the Athens module proxy in CI
- (Maintenance) Bump govulncheck to v1.11.0
- (Maintenance) Release the images and files of a preview in CI: the git tag x.y.z is set on the commit of its x.y.z-preview-n, whose VERSION is x.y.z, and builds nothing
- (Maintenance) Generate the same manifests with Helm 3 as with Helm 2 in make manifests, and store them with the release files in CI
- (Maintenance) Build all release files in CI: the binaries for linux, darwin and windows (amd64 and arm64), the manifests and the Helm charts, checked against the committed ones on a release, which now needs an approval before production
- (Maintenance) Build the preview images (standard and UBI) in CI from a git tag x.y.z-preview-n, promote and sign them as releases and push them to the public preview repository
- (Maintenance) Release the images (standard and UBI) to production in CI from a git tag x.y.z equal to VERSION: built from the tagged commit, promoted through dev and QA, signed in each stage and pushed to the public registry
- (Maintenance) Promote the signed dev images (standard and UBI) of master to QA in CI, sign them with the QA key and push them with their signature to the public registry
- (Maintenance) Sign the multi-arch dev images (standard and UBI) with the dev key in CI and verify the signature
- (Bugfix) (Security) Protect the platform link (connector) sidecar API: authenticate its external listener when the deployment is authenticated (caller tokens are validated through the AuthenticationV1 service, new Integration services auth type), authorize each external call (CreateJob/GetJob/ListJobs/CancelJob/GetInfo) as link:<Action> against the link id when RBAC is enforced (new integration.link.v1.rbac flag), serve only the external API on the network listener (the connector-facing internal API stays on loopback) and validate the job id and file name of link file uploads against path traversal
- (Bugfix) (Security) Require the rbac:Pool* permission for the snapshot streams of the authorization pool service (GetPolicy, GetRole, GetUserRoleBinding, GetGroupRoleBinding), which served every policy, role and binding to any authenticated caller; the operator now binds every ArangoPermissionToken to the new managed:system:rbac-sync role so workloads keep syncing the RBAC state they evaluate permissions on
- (Feature) Gateway upstream TLS: the gateway now negotiates TLS 1.3 with its https destinations and offers the curves X25519, P-256, P-384 and P-521 (before it stopped at TLS 1.2 with X25519 and P-256, so a TLS 1.3 only destination or one with a P-384 certificate was answered with 503); set the version range with spec.gateway.upstream.tls.minVersion and maxVersion (TLSv1.2 or TLSv1.3) and the curves with spec.gateway.upstream.tls.curves, in FIPS 140 mode (fips140 feature) only the NIST curves are offered and accepted
- (Bugfix) Give every Helm action its own copy of the Kubernetes REST config, so concurrent Helm installs, upgrades and uninstalls no longer send requests to each other's API group and fail with "the server could not find the requested resource"
- (Feature) Gateway access log: spec.gateway.logs.access.enabled (default false) makes the gateway write one line per handled request to its standard output, in the format set by spec.gateway.logs.access.format or a default one with the response flags and upstream failure reason
- (Bugfix) (Security) Always require an authenticated caller and the matching permission for minting tokens (AuthenticationV1 CreateToken) and for the RBAC management API, also while RBAC runs in permissive mode: there a caller without credentials was admitted as system:anonymous and allowed everything, so any in-cluster caller could mint a token for any user (including root) and rewrite RBAC policies, roles and bindings
- (Bugfix) (Security) Authenticate the gateway config-push control channel (EnvoyConfigV1) with the cluster JWT (new JWT services auth type; an unknown auth type is now rejected instead of leaving the listener open) and serve it over TLS on a secured deployment: its network listener accepted every in-cluster caller as a superuser, so anyone could push or read the gateway routing config; Push, Activity, Status and the config stream (ADS) now require a superuser (server) token, and the operator's token is sent on the TLS connection (the optional-TLS dialer dropped the caller's options on the TLS attempt)
- (Bugfix) On upgrade, migrate existing authorization role-binding storage keys from the legacy ambiguous "<subject>:<role>" format to the length-prefixed format, so bindings created through the management API before the fix keep granting their role instead of silently no longer matching
- (Bugfix) Attribute each authorization role binding to the exact user or group it was created for: resolve and list bindings by the full (subject, role) key instead of a "subject:" prefix scan, and store them under a collision-free key, so a subject whose name is a colon-prefix of another's binding key (e.g. a user named root:managed) no longer inherits or lists that subject's bindings
- (Bugfix) (Security) Reject path-restricted tokens (the allowed_paths claim: the metrics exporter token and the probe tokens in the Pod spec) as an identity in the sidecar JWT authenticator and the AuthenticationV1 Validate call: they carry no username, so they were treated as a superuser by the RBAC management API and token minting; the gateway now passes a request carrying such a token on as unauthenticated, leaving the token for ArangoDB to check against its allowed paths
- (Feature) Require authentication on gateway routes when RBAC is enforced (authorization sidecar in Central mode): every ArangoRoute with a destination and the built-in /_management (RBAC management API) route reject unauthenticated requests at the gateway, regardless of the route's own authentication.type
- (Bugfix) (Security) Close two unauthenticated superuser paths into the central-services sidecar of an authenticated deployment: its health listener (routable, no authentication or TLS) served every service handler besides the gRPC health service and now serves the health service only, and its unix socket trusted every caller, so a request forwarded by the network-exposed HTTP gateway (the RBAC management API, /_management/permissions/...) acted as superuser - the socket now enforces the authenticator, in-process clients authenticate with a server token (the token authorization scheme is accepted next to bearer) and the gateway forwards the caller's token
- (Feature) Make the gateway (Envoy) listen on IPv6 as well as IPv4: the gateway listener binds the IPv6 wildcard address with IPv4 compatibility instead of the IPv4 wildcard address only, so the gateway is reachable in IPv6 and dual-stack clusters; with spec.disableIPv6 set it keeps listening on IPv4 only
- (Bugfix) Report a denied meta batch read (MetaV1 GetBatch) as PermissionDenied: every key is now authorized before any is read, instead of the denial being wrapped by the parallel read into an Unknown error after the permitted keys were already fetched
- (Bugfix) (Security) Reject storage (StorageV2) object paths with a parent ('..') or current ('.') directory element: the storage backends resolve them while building the object key, so such a path reached objects outside the path prefix the caller was authorized for, and outside the deployment's bucket prefix
- (Feature) Reuse the AWS ALB per-request trace id (X-Amzn-Trace-Id) as the platform request id when the ALB authentication integration is active, instead of generating a new one, so platform and load-balancer logs share a single identifier
- (Maintenance) Harden the authentication cookies: mark the login JWT cookie HttpOnly and SameSite=Strict, add HttpOnly to the OpenID session and redirect cookies, tighten the OpenID cookies from SameSite=None to SameSite=Lax (kept so the identity-provider callback still works), and set the Secure attribute only when the originating request used https so an insecure (plain-http) platform and same-domain WebSockets keep working
- (Maintenance) Scan the arm64 dev images (standard and UBI) in the image CVE scan, which ran without --platform and so only ever scanned the linux/amd64 image of the multi-arch tag
- (Feature) Collect per-route upstream activity in the gateway integration sidecar by periodically scraping the co-located Envoy admin stats (exposed on the loopback admin endpoint in both the filesystem and ADS/push bootstraps), keyed by the route namespace/name (the cluster alt_stat_name), and expose it to the operator over the EnvoyConfigV1 Activity RPC
- (Feature) Set the Envoy cluster alt_stat_name of each ArangoRoute-backed gateway destination to the owning route's namespace/name, so per-route gateway upstream stats are attributable to the ArangoRoute instead of an opaque hashed cluster name
- (Improvement) Mount the operator feature ConfigMap into all sidecars (operator-managed, profile-injected, and native sidecars) so feature flags are visible to them, not only to the arangod container; a feature-ConfigMap-only change is applied as a silent rotation
- (Feature) Add the native-sidecars feature (Kubernetes 1.29+, disabled by default): run the metrics exporter and the integration (central-services) sidecars as Kubernetes native sidecars (init containers with the Always restart policy), so the kubelet starts them before and tears them down after the ArangoDB container; when active the now-redundant shutdown integration profile (custom ordered-shutdown handler) is not rendered. Integration sidecars injected into other pods via an ArangoProfile (e.g. a Kubernetes Job's pod) are likewise rendered as native sidecars (new scheduler container restartPolicy), so those pods complete once their main container exits
- (Feature) Split debug-output-on-shutdown into a standalone debug-output integration that uploads the /debug volume to platform storage on process termination (SIGTERM), decoupling it from the shutdown integration so it works with native sidecars
- (Feature) Support environment credentials for the platform storage S3 backend via an AWS_ENV_AUTH marker in the credentialsSecret (AWS SDK default credential chain: EKS Pod Identity, IRSA, environment variables, instance role); no ArangoPlatformStorage API change
- (Feature) Stamp the authenticated caller identity on platform storage S3 requests: a User-Agent marker on every request and x-amz-meta object metadata on writes, so operations can be attributed beyond the shared IAM / Pod Identity principal
- (Feature) Add services.<service>.enabled (default true) to the generated Platform release chart, so a bundled service can be skipped by setting it to false without creating its ArangoPlatformService
- (Feature) Allow a feature to declare a Kubernetes version constraint, gated by a dedicated SupportedKubernetesVersion check against the discovered cluster version (empty constraint defaults to any, shown as "Any" in the feature table)
- (Feature) Trace each sidecar->central proxied call (method, code, duration) at debug level, and surface all upstream error codes
- (Feature) Add the pass-sidecar-debug-options feature (disabled by default, replaces sidecar-debug): propagate the operator's --log.level to the integration and internal authorization sidecars, so a single operator-level setting turns on sidecar (incl. the sidecar->central proxy) debug logging
- (Documentation) Reorganize the operator documentation (add a Resources section, attach orphaned pages, link every feature to its reference page) and document the X-Arango-Platform-Request-Id gateway request-correlation header
- (Maintenance) Bump golang.org/x/net to v0.64.0 (clears CVE-2026-78661, CVE-2026-97045, CVE-2026-97044 and CVE-2026-97047), which moves x/crypto to v0.60.0, x/sys to v0.50.0, x/text to v0.44.0, x/term to v0.48.0 and x/sync to v0.25.0

## [1.4.8](https://github.com/arangodb/kube-arangodb/tree/1.4.8) (2026-11-26)
- (Bugfix) Exempt the authentication token-check (AuthenticationV1.Validate) from the integration sidecar's auth gate, so it is reachable without credentials (like health checks) while CreateToken and other privileged operations stay gated
- (Feature) Add the apply-profile-all-to-init-containers feature (disabled by default): also apply the ArangoProfile container.all template to init containers
- (Feature) Skip rotate-on-profile-change eviction for pods marked not safe to evict (cluster-autoscaler safe-to-evict=false or Karpenter do-not-disrupt/do-not-evict=true)
- (Documentation) Document injecting custom CA certificates into all Platform pods via an ArangoProfile, and the S3 storage caSecret for private-CA endpoints
- (Documentation) Document the Enforced RBAC feature and link it and Central Services to the Platform RBAC enabling guide in the feature table
- (Documentation) Update the Platform RBAC documentation (policies, roles, bindings, tokens, identity, enabling and FAQ)
- (Feature) Add the rotate-on-profile-change feature (disabled by default): a periodic scan evicts pods selected by an ArangoProfile whose stamped profiles.arangodb.com/checksum no longer matches the current resolved checksum, so a changed profile propagates to running pods
- (Bugfix) Merge the ArangoProfile nodeSelector into the pod's existing node selector instead of replacing it, so chart- or workload-set keys are preserved and a profile that sets no nodeSelector no longer wipes it
- (Bugfix) Set INTEGRATION_ARANGO_JWT_FOLDER on the authentication integration profile (co-located with the cluster JWT volume it mounts) instead of the shared integration sidecar, so a deployment served by the central integration service no longer points the sidecar at an unmounted token folder and fails every proxied call with Unauthenticated
- (Feature) Add operator.env and webhooks.env chart values to inject custom environment variables into the operator and webhooks containers
- (Maintenance) Build with Go 1.27 and upgrade golangci-lint to v2
- (Maintenance) (Security) Gate the FIPS-only algorithm switches (SHA-224 CRD/CA checksums, SHA-256 pod/resource-name hashes, AES-GCM in-module random nonce) behind the Go FIPS runtime mode (crypto/fips140.Enabled), so non-FIPS operators keep their existing checksums, resource names and ciphertext format unchanged on upgrade
- (Bugfix) (Security) Use AES-GCM with an in-module random nonce (NewGCMWithRandomNonce) for meta integration encryption, so the operator runs with GODEBUG=fips140=only (the on-the-wire format is unchanged, so existing encrypted data stays readable)
- (Bugfix) (Security) Use SHA-256 instead of SHA-1 for pod-name and resource-name hashes, so the operator runs with GODEBUG=fips140=only
- (Bugfix) (Security) Use SHA-224 instead of MD5 for CRD and CA checksums, so the operator runs with GODEBUG=fips140=only
- (Maintenance) (Security) Move RBAC enforcement for the authentication, meta and storage integration services into a shared WithRBAC wrapper applied only in the central sidecar (so the standalone integration services no longer require an authorization evaluator), and drop the per-deployment authentication v1 profile when the central integration service serves the deployment (GatewaySidecarEnabled), matching the meta v1 and storage v2 profiles
- (Bugfix) (Security) Authorize CreateToken against the verified caller identity instead of the caller-supplied request user and roles, and authorize each assigned group (authentication:CreateTokenGroup), so a caller cannot mint a token by naming a privileged user or claiming roles
- (Documentation) Document the ALB gateway authentication type: how the gateway trusts the identity forwarded by an AWS Application Load Balancer that terminates OIDC (x-amzn-oidc-data), with a configuration reference and setup example
- (Bugfix) Treat an AlreadyExists conflict as success when auto-creating an authenticated user in the Envoy auth users extension, instead of re-fetching by name and failing with "user not found" for usernames the server does not resolve in the request path (e.g. containing '+')
- (Documentation) Correct the INTEGRATION_AUTHORIZATION_MODE_COREDB environment variable docs to list RBAC as a value, reported when the rbac-coredb feature enables core-level enforcement
- (Bugfix) (Security) Resolve the caller identity at the central integration service when it serves the deployment: drop the per-deployment authentication v1 profile so authentication is handled centrally, and preserve a forwarded caller authorization header on integration client calls instead of overriding it with the service token
- (Bugfix) (Security) Enforce the authorization sidecar's health and RBAC permission checks (rbac:Refresh) on the /_management/permissions/refresh endpoint, which previously refreshed the authorization pools without any authentication or authorization
- (Bugfix) (Platform) Report CoreDB inventory authorization as RBAC when the rbac-coredb feature enforces core-level RBAC, instead of always downgrading it to Native, matching the integration sidecar's INTEGRATION_AUTHORIZATION_MODE_COREDB
- (Feature) (Platform) Hibernate ArangoPlatformService and ArangoPlatformWorkflow in chart-requirement dependency order: track the request with a Hibernating condition and the effective state with the Hibernated condition, holding hibernation while another object still depends on the chart and holding wake-up while a chart it requires is still hibernated
- (Feature) (Platform) Evaluate custom chart requirements (requirement keys referencing other ArangoPlatformCharts) against a shared chart cache and gate the install/upgrade on the RequirementsFulfilled condition for both ArangoPlatformService and ArangoPlatformWorkflow
- (Documentation) Link the ArangoDB Platform Releases portal (https://releases.license.arango.ai/) from the Platform installation file schema
- (Feature) (Platform) Add a RequirementsFulfilled condition to ArangoPlatformService that evaluates the chart's reserved ArangoDB and Operator version requirements against the bound deployment's ArangoDB version and the operator's own version, gating the install/upgrade until they are satisfied

## [1.4.7](https://github.com/arangodb/kube-arangodb/tree/1.4.7) (2026-11-03)
- (Bugfix) (Collector) Write the member startup event through the database client service (a Coordinator, or the single server) instead of the member's local 127.0.0.1 endpoint, so DBServer and agent events reach the central _events collection the member.startup inventory reads instead of a node-local collection
- (Documentation) Update the supported Kubernetes versions table to each provider's current latest release (GKE/AKS/EKS/BareMetal/Minikube/Other up to 1.37, IBM Cloud up to 1.36, OpenShift up to 4.22)
- (Bugfix) (Security) Bump the Go toolchain to 1.26.10 and github.com/go-jose/go-jose/v4 to 4.1.6 to clear the HIGH image CVEs CVE-2026-111943 (crypto/x509 man-in-the-middle via untrusted intermediate certificates) and CVE-2026-116587 (go-jose JWK RSA-parameter denial of service)
- (Bugfix) (Security) (Gateway) Bump the bundled Envoy image to v1.39.6 (latest 1.39 patch) to clear the statically-linked Brotli decoder RCE CVE-2026-111497 (fixed in 1.39.3, CISA KEV) which version-based scanners cannot see in the Bazel-built Envoy binary, plus the subsequent 1.39.4-1.39.6 patch fixes

## [1.4.6](https://github.com/arangodb/kube-arangodb/tree/1.4.6) (2026-10-19)
- (Feature) Enable the collector postStart lifecycle hook feature by default
- (Maintenance) Route the image CVE scan to the kube-arangodb-enterprise-preview repo for -preview VERSIONs so it pulls the actually-published preview image instead of failing with MANIFEST_UNKNOWN on the release repo
- (Documentation) (Platform) Wrap the Helm-templated code blocks in the platform Links "Building a link" and Developer Guide docs in Jekyll `{% raw %}` so the published site stops interpreting `{{ ... }}` as Liquid and blanking every templated YAML field
- (Bugfix) (Security) Bump the Go toolchain to 1.26.9 and golang.org/x/net, google.golang.org/grpc, go.opentelemetry.io/otel/sdk, oras.land/oras-go/v2 and github.com/klauspost/compress to clear all called govulncheck findings
- (Bugfix) (Security) (Gateway) Bump the bundled Envoy image to v1.39.1 and the go-control-plane/envoy xDS module to v1.39.0 to clear the Envoy CVEs fixed through the 1.39.1 release (path-matching/auth bypass, HTTP/3 use-after-free, TLS certificate-parsing DoS)
- (Bugfix) Register the ArangoPermissionRoleGroupBinding GVR so the debug package can collect it instead of panicking with 'Unable to get GVR' during state dumps
- (Feature) (RBAC) Support an `x-arangodb-authorization-refresh: true` request header on AuthorizationV1 Evaluate/EvaluateMany/EvaluateToken/EvaluateTokenMany that re-pulls the RBAC pools before evaluating, giving callers read-your-writes consistency against a just-changed, still-streaming sidecar cache
- (Bugfix) (Platform) Make the member-startup License Manager inventory query version-agnostic (guard FOR operands against null and move the per-attribute subquery out of the ternary) so the collector inventory works on all supported ArangoDB versions instead of failing with an AQL 'collection or array expected ... null' error
- (Bugfix) (Gateway) Resolve the gateway config-push mode through nil-safe DeploymentSpecGateway accessors so the config-push plan builder no longer panics for deployments without a spec.gateway
- (Bugfix) (Integration) Gate the per-deployment (local) meta.v1/storage.v2 integrations on the GatewaySidecarEnabled condition instead of the central-services feature flag, so they match the central routing and are never left served neither locally nor centrally
- (Feature) (RBAC) Add a Refresh RPC to the AuthorizationV1 integration that forces its authorization cache to re-pull the current state from the pool service, so a just-written policy/role/binding becomes visible immediately instead of on the next streamed update
- (Bugfix) (RBAC) Refresh the backing pool from the store on every get/update/list of policies, roles and role bindings in the authorization API so callers never see stale in-memory state
- (Bugfix) (RBAC) Return NotFound instead of Internal when removing a user or group role binding that does not exist
- (Feature) (ArangoLink) Rewire the job store to a state-in-key layout (ToDo/Pending/Finished/Failed/Cancelled buckets, modelled on the ArangoDB agency job lifecycle) with MetaV1 Move for atomic state transitions, add numeric job priority (higher first, FIFO tie-break via a creation-epoch-prefixed job id), and pick up jobs by listing only the ToDo bucket instead of scanning every job
- (Feature) (MetaV1) Add a Move operation that atomically renames an object from one key to another within a single transaction, with optional source-revision precondition
- (Feature) (RBAC) Add the ArangoPermissionRoleGroupBinding CRD (registration only; spec and reconcile handler follow separately)
- (Feature) (RBAC) Add group role bindings to the authorization sidecar: a dedicated group-binding pool with Assign/Replace/Remove/List gRPC (and pool streaming), and both evaluation paths union the roles bound to the groups carried in the request's token groups claim with the user's direct bindings
- (Feature) (RBAC) Add the ArangoPermissionRoleGroupBinding CRD and operator handler, reconciling a role-to-group binding (with scope) into the authorization sidecar's group-binding pool
- (Bugfix) (Gateway) Include the gateway TLS-keyfile finalizer in ManagedFinalizers so it is removed during deployment cleanup, instead of leaving gateway pods stuck terminating after the ArangoDeployment is deleted
- (Bugfix) (Gateway) Key the gateway inventory delivery mode and reported config revision on the per-deployment resolved mode (GatewayDynamicModePush) instead of the global gateway-config-push feature flag, so a static (non-dynamic) gateway reports the config checksum and its GatewayConfig condition propagates instead of hanging deployment readiness
- (Feature) (Platform) Tag collector startup events with the SHA256-hashed arangod member id (sourced from a new ARANGODB_OVERRIDE_MEMBER_ID env, allowlisted in the rotation compare) and add a License Manager inventory fetcher that enumerates DBServers and Coordinators (or the single server) via cluster health and reports each member's latest startup values as ARANGO_MEMBER_STARTUP items with the serverID and nodeName SHA256-hashed and the podUID/bootID as dimensions (members present in health without a startup event still yield a marker item); skipped when the _events collection is absent
- (Feature) Emit the arangod data volume (/data) total and available size as collector startup event metrics (data_storage / data_storage_available)
- (Feature) (Chart) Add a seaweedfs storage mode to the arango-deployment chart that starts a single-pod SeaweedFS and backs an S3 ArangoPlatformStorage with it
- (Bugfix) Register the ArangoPlatformWorkflow GVR so the debug package can collect it instead of panicking during state dumps
- (Feature) (Platform) Reflect the requested hibernation state on a Hibernated status condition of ArangoPlatformService and ArangoPlatformWorkflow
- (Feature) Add spec.hibernate to ArangoDeployment (behind the hibernate feature flag): enable maintenance mode, shut all members down group by group into a new Hibernated member phase (keeping volumes), and force the deployment's platform Services & Workflows into their hibernated form; clearing it wakes the deployment back up
- (Feature) (Gateway) In push mode, serve the gateway inventory inline in the ADS-pushed config instead of from a mounted file, so inventory changes propagate immediately over ADS rather than being read out of band from the ConfigMap
- (Feature) (Gateway) Seed the gateway config-push sidecar's initial ADS snapshot from the mounted CDS/LDS ConfigMaps, so a restarted gateway serves the last-known-good local config immediately instead of waiting for the operator to push
- (Feature) Inject the Pod UID as the MY_POD_UID lifecycle env into ArangoDB and sidecar containers (allowlisted in the rotation compare so adding it does not trigger a member rotation) and tag the collector startup event with podUID and nodeName dimensions
- (Feature) Expose the container CPU/memory requests and limits as MY_CPU_REQUESTS/MY_CPU_LIMITS/MY_MEMORY_REQUESTS/MY_MEMORY_LIMITS downward-API lifecycle envs (allowlisted in the rotation compare) and emit them as collector startup event metrics
- (Feature) (Gateway) Deliver the dynamic gateway config via ADS push from the operator (sidecar-served, SuperUser-authenticated) by default, gated behind the gateway-config-push feature; disabling the feature falls back to the mounted ConfigMap
- (Bugfix) (Gateway) Advertise WebSocket-over-HTTP/2 (Extended CONNECT) only for destinations with an HTTP/2 upstream and enable it on that upstream cluster; HTTP/1 upstreams keep the classic WebSocket upgrade
- (Feature) (Platform) Add spec.hibernate on ArangoPlatformService and ArangoPlatformWorkflow to inject the hibernated flag into the chart values
- (Bugfix) (Platform) Grant the platform operator RBAC to manage NetworkPolicies so it can install platform charts that define them
- (Feature) (Platform) Discover platform service Helm releases by label and create an ArangoPlatformWorkflow for each behind the platform-workflow-discovery feature
- (Feature) (Platform) Discover and reflect an existing Helm release in the status of a chart-less ArangoPlatformWorkflow
- (Feature) (Platform) Collect ArangoPlatformWorkflow resources in the debug package
- (Maintenance) Bump Helm to v3.21.4, dropping the containerd and golang.org/x/crypto/openpgp dependencies (clears GO-2026-5932/5622/5338/5064)
- (Feature) (Platform) Add ArangoPlatformWorkflow CRD
- (Feature) (Platform) Allow SchedulerV2 Integration to manage ArangoPlatformWorkflow resources instead of calling Helm directly behind the scheduler-v2-workflow feature flag
- (Maintenance) Bump Go toolchain to 1.26.8 and fix go vet printf findings in logging calls surfaced by it
- (Maintenance) Bump Kubernetes libraries to 1.34.11
- (Maintenance) Bump Kubernetes libraries to 1.35.8
- (Maintenance) Bump Kubernetes libraries to 1.36.4
- (Bugfix) Introduce a correct util.Version comparator (numeric, 4-part and pre-release aware) and use it for all version gates, feature constraints and comparisons, replacing the go-driver Version.CompareTo whose lexicographic sub-part fallback mis-ordered versions such as 3.12.11 below 3.12.8

## [1.4.5](https://github.com/arangodb/kube-arangodb/tree/1.4.5) (2026-09-02)
- (Bugfix) Serve the serving-member sidecar management API on a routable external HTTP endpoint (TLS per deployment settings) so the platform gateway can reach `/_management` cross-Pod, keeping the internal HTTP endpoint loopback-only for arangod
- (Feature) Add gateway `ALB` authentication type that trusts identity from an AWS Application Load Balancer terminating OIDC by verifying the signed `x-amzn-oidc-data` token
- (Maintenance) Register the sidecar authentication.v1 and authorization.v1 integrations through the default integration registry instead of wiring them by hand (no behaviour change; both self-enable only when authentication is configured)
- (Feature) (Chart) Expose gateway SSO in the arango-deployment chart via `deployment.platform.authentication` (type `OpenID`/`ALB` + an existing config `secretName`)
- (Feature) (Chart) Expose `deployment.platform.createUsers` in the arango-deployment chart to render `spec.gateway.createUsers` (create gateway-authenticated users in ArangoDB)
- (Bugfix) (Chart) Emit the platform release image list with `overridePaths` as a list so an image used at several values paths keeps all of them (previously only the first was kept)
- (Feature) Add the `--sidecar.unix.enabled` flag (default true) to the serving-member sidecar so the internal UNIX socket - and its directory creation - can be disabled
- (Documentation) Document the RBAC permissions (action/resource) enforced by the Meta V1, Storage V2, Authorization V1 and Authentication V1 integration services
- (Maintenance) Bump the Go toolchain to go1.25.13, clearing 7 known standard-library vulnerabilities (net/url, html/template, crypto/tls, net/http, encoding/xml, encoding/asn1)
- (Bugfix) Set the Envoy node identity in the static gateway bootstrap so SDS-served TLS initializes (a static-config gateway otherwise crashed with `TlsCertificateSdsApi: node 'id' and 'cluster' are required`)
- (Bugfix) Build the platform release chart's aggregated image list only from each chart's root `images` map (not its `images.yaml`), so unowned upstream dependency images (e.g. busybox, curl, grafana-image-renderer) stay out
- (Feature) Add a dedicated `--timeout.license-manager` (default 30s) for the ArangoDB License Manager API call (license generation), so a slow License Manager does not fail licensing within the general 5s ArangoDB request timeout
- (Maintenance) Raise the default reconciliation timeout (`--timeout.reconciliation`) from 1 to 2 minutes
- (Feature) Validate gateway serving certificates (endpoint verification, expiry margin and alt-name match) like arangod members and trigger keyfile renewal + restart when required
- (Feature) Deliver the gateway's TLS certificates (internal and SNI) to Envoy via filesystem SDS with a watched directory, so a rotated certificate is reloaded in place without restarting the gateway
- (Maintenance) Add a finalizer to gateway Pods that cleans up the member TLS keyfile secret when the gateway member is removed
- (Maintenance) Lint all Helm charts in CI via `make helm-lint`; fix the `platform-storage` passwords template document separator and add the missing `apiVersion` to the `kube-arangodb-crd` chart
- (Documentation) Add a README for the `platform-storage` chart and reference it from `docs/helm.md`, the MinIO storage-integration docs and the main README
- (Feature) (Chart) Add the arango-deployment Helm chart that renders an ArangoDeployment (Single, Cluster or ActiveFailover) with schema-validated values for the common use-cases and a deep-merged spec override; the chart can also render an ArangoPlatformStorage backend (s3, gcs, azureBlobStorage) or deploy an in-cluster MinIO
- (Bugfix) Report `INTEGRATION_AUTHORIZATION_MODE_COREDB` as `RBAC` when the `rbac-coredb` feature enables core-level RBAC enforcement (`--server.external-rbac-service`); it was always downgraded to `Native`
- (Feature) Add the hidden `rbac-coredb` feature (requires `rbac-enforced` and `central-services`) that points the serving member's arangod at the local authorization integration sidecar via `--server.external-rbac-service`
- (Feature) Allow an svc HTTP gateway to opt into plain HTTP, honoured only on a loopback address (a routable/0.0.0.0 listener is always served with TLS); the serving-member sidecar's HTTP gateway binds loopback and opts in, while its gRPC endpoint keeps TLS
- (Feature) Mark the JWT/TLS/Encryption `*StatusUpdate` actions and `ArangoMemberUpdatePodStatus` as internal so a pure status/propagation write does not hold the deployment out of the `UpToDate` condition
- (Bugfix) (Gateway) Sign the integration sidecar's ArangoDB client token locally from the mounted cluster JWT secret (`database.auth`) instead of minting it via the central authorization CreateToken RPC, so gateway `/_login` works under central services with `rbac-enforced`
- (Bugfix) Default the integration sidecar `database.source` collection to `_graphs` instead of `_statistics`, so integration backing collections (meta/events) are created on ArangoDB versions that no longer ship the `_statistics` system collection
- (Documentation) Document the `harden` feature (docs/features/harden.md) and the arangod arguments it appends
- (Feature) Add the `harden` feature (requires `secured-containers`, disabled by default) that appends hardening arguments to the arangod server containers, and in cluster mode constrains replication for >=2 DBServers (default replication factor min(DBServers, 3), minimum replication factor 2, and write concern 2 when the default replication factor is 3)
- (Feature) (Security) Gate authentication token creation behind the authorization integration (IAM) when central services are enabled and asymmetric signing keys are in use (the remote-validation prerequisite), and remove the static `token.allowed` allow-list
- (Feature) Add the `enable-arango-deployment-status` feature (disabled by default); the chart ships the status subresource on the ArangoDeployment v1 CRD, the operator ensures it when the feature is enabled and, when disabled, leaves it as the chart ships it (neither adds nor removes it)
- (Feature) Write the ArangoDeployment status through the status subresource (detected via cached discovery) when it is served, falling back to a status patch otherwise
- (Bugfix) (Gateway) Fix Envoy auth: keep hashing the auth response side-effect free (do not sort the shared groups slice in place) and preserve headers added by earlier handlers when stripping the cookie on cookie authentication
- (Feature) (Gateway) Allow WebSocket upgrades over HTTP/2 by enabling RFC 8441 Extended CONNECT (allowConnect) on the gateway downstream listener, gated behind the hidden `gateway-websockets` feature (enabled by default) and a destination declaring a websocket upgrade
- (Bugfix) Strip the pre-release/build suffix (e.g. `-devel`) from the detected ArangoDB version so version and feature gates compare numerically instead of mis-ordering nightly builds below release versions
- (Feature) Inventory Collector writing a startup event to the ArangoDB `_events` collection (created if missing) on each member boot when the (hidden) collector feature is enabled
- (Bugfix) (Platform) Propagate service overrides into the generated release values.yaml and deep-merge chart overrides onto chart defaults instead of dropping them
- (Maintenance) Bump golang.org/x/text to v0.39.0 and golang.org/x/net to v0.56.0 to fix known vulnerabilities
- (Maintenance) Bump google.golang.org/grpc to v1.82.1, go.opentelemetry.io/otel/sdk to v1.43.0 and oras.land/oras-go/v2 to v2.6.1 to fix known vulnerabilities
- (Feature) (Platform) Aggregate the container images declared by each bundled chart's images.yaml into a Container Images section of the generated platform release chart README and an aggregated images.yaml for air-gapped mirroring
- (Maintenance) Fix a data race in the test log scanner that made Test_Apply flaky by guarding its shared buffer
- (Feature) (Platform) Support Azure client-certificate authentication for Azure Blob Storage via a native `kubernetes.io/tls` `clientCertificateSecret`, mutually exclusive with the client-secret `credentialsSecret`
- (Feature) (RBAC) Create the operator managed predefined RBAC roles in the authorization sidecar after root user creation (super-admin bound to the root user with `*` scope; other roles created empty), recreating and repairing them via a throttled high plan builder, and allow extending a predefined role by attaching policies through the binding reference `direct` field; the reserved super-admin role cannot be assigned or modified by customer bindings
- (Feature) (Platform) Generate README.md in the platform release chart and validate chart overrides against each subchart values.schema.json

## [1.4.4](https://github.com/arangodb/kube-arangodb/tree/1.4.4) (2026-07-20)
- (Bugfix) (Platform) Recover Helm releases stuck in a pending state (roll back pending upgrades/rollbacks, uninstall pending installs) instead of retrying the upgrade forever
- (Maintenance) Bump Kubernetes to v0.33.13, Go toolchain to 1.25.12, Envoy to v1.37.5 and other dependencies (regclient, containerd, golang.org/x/net) to fix known vulnerabilities
- (Feature) Mount lifecycle volume read-only in runtime containers when the secured-containers feature is enabled
- (Feature) Set RuntimeDefault seccomp profile on managed pods when the secured-containers feature is enabled
- (Feature) (Chart) Harden operator chart: seccompProfile RuntimeDefault, runAsGroup/fsGroup, automountServiceAccountToken, HA-gated RollingUpdate + PodDisruptionBudget
- (Bugfix) Detect context deadline/cancellation through standard Unwrap() error chains (e.g. net/http *url.Error, go-driver v1)
- (Bugfix) Disable member maintenance when a not-Ready DBServer leads failover-capable shards
- (Bugfix) Do not fail on removed operator flags; deprecate, hide and ignore --operator.deployment-replication, --operator.apps, --operator.ml and --operator.analytics
- (Feature) (RBAC) Add ArangoPermissionRoleUserBinding handler
- (Feature) (Gateway) Use HTTP/2 for the default upstream to ArangoDB (hidden feature `gateway-default-http2`, enabled by default)
- (Bugfix) (RBAC) Fix scope evaluation, pool propagation, missing indexes, and add APIRefresh endpoint
- (Feature) Remove Replication operator, ArangoDeploymentReplication CRD, go-helper and go-driver v1 dependencies
- (Maintenance) Merge enterprise module into community, remove build tags and private dependencies
- (Feature) (Platform) Add ArangoPlatformLink CRD and Connector V1 integration
- (Bugfix) Add missing CRDs
- (Improvement) Refactor operator to use context.Context instead of stopCh, add CRD sync timeout (30s) and waitForCRD timeout (15s)
- (Feature) (RBAC) Design adjustments
- (Feature) (Platform) Improve Chart Generator
- (Design) Add OpenTelemetry integration design for ArangoProfile
- (Improvement) Expose Docker base image as overridable Makefile variable (BASEIMAGE)
- (Bugfix) Fix async context for backup restore, compact member, and rebuild outsynced shards actions after Driver V1 removal
- (Feature) (Scheduler) Allow SecurityContext in ArangoProfile Generic (all) container template
- (Feature) (Scheduler) Add Description and Tags to ArangoProfile and expose in Inventory
- (Feature) (Platform) Storage V2 Central Service
- (Feature) Remove ArangoML operator and all related CRDs (ArangoMLExtension, ArangoMLStorage, ArangoMLBatchJob, ArangoMLCronJob)
- (Maintenance) Deprecate --operator.ml CLI flag (hidden, warns if used)
- (Feature) Remove Analytics operator and GraphAnalyticsEngine CRD
- (Maintenance) Deprecate --operator.analytics CLI flag (hidden, warns if used)
- (Feature) Remove Apps operator and ArangoJob CRD
- (Maintenance) Deprecate --operator.apps CLI flag (hidden, warns if used)
- (Bugfix) Fix CircleCI path-filtering on master branch
- (Feature) (Platform) License Generate TTL Flag
- (Maintenance) Bump Kubernetes libraries to v0.33.12
- (Maintenance) Bump Envoy to v1.37.2 and go-control-plane/envoy to v1.37.0
- (Bugfix) Add missing `testing` build tag to `pkg/util/tests/azure.go`
- (Design) Add Platform Metrics Integration design document
- (Feature) Remove DriverV1, fix gateway inventory non-JSON responses, imagePullSecrets rotation loop, and backup finalizer infinite loop

## [1.4.3](https://github.com/arangodb/kube-arangodb/tree/1.4.3) (2026-04-23)
- (Bugfix) Fix Community image discovery
- (Maintenance) Bump go-jose to v4.1.4 (CVE-2026-34986)
- (Feature) (OIDC) State
- (Maintenance) Bump google.golang.org/grpc to v1.80.0 (CVE-2026-33186)

## [1.4.2](https://github.com/arangodb/kube-arangodb/tree/1.4.2) (2026-04-08)
- (Bugfix) (Platform) Permission Token CRD
- (Feature) Add Backup Owner during creation
- (Feature) (Platform) MetaStore Secrets
- (Maintenance) Unify Conditions Handling
- (Feature) Unify Token Loader helpers
- (Feature) (Platform) Extend Authorization Policies
- (Feature) Unify Database structure creation
- (Feature) (Platform) Sidecar
- (Feature) (Platform) Sidecar Initial Resources
- (Feature) (Platform) Extend Gateway Options
- (Feature) (Platform) Sidecar Feature
- (Feature) (Platform) Sidecar Auth
- (Feature) (Platform) Integration Unix Connection
- (Feature) (Platform) Asymmetric Key Support
- (Feature) Upgrade 4.0 process
- (Bugfix) (Platform) Fix empty Endpoints Slice
- (Feature) (Platform) Authn PublicKey Support
- (Feature) Introduce ArangoD Data Helper
- (Maintenance) Bump Kubernetes to 1.33
- (Feature) (Platform) Authorization Central Service
- (Feature) (Platform) Permission RBAC
- (Feature) (Platform) Permission Role & Policy CRD
- (Feature) (Platform) (Proxy) Meta V1
- (Feature) (Platform) Permission evaluation endpoint
- (Maintenance) UBI 9 Image
- (Feature) (Platform) Central Service Feature
- (Bugfix) (Platform) Fix RBAC Resource Evaluation
- (Platform) Storage Chart
- (Feature) (Platform) Package Chart Generation
- (Feature) (DebugPackage) CrashHandler Data
- (Feature) (DebugPackage) Activities
- (Feature) (Platform) Package Copy CLI
- (Feature) (Platform) MetaV1 GetBatch
- (Feature) Switch Endpoints to EndpointSlices
- (Feature) Ensure License Grace Period
- (Feature) (Platform) Allow Service Chart change
- (Feature) Proxy CLI Options
- (Bugfix) Reduce JWT Generation Calls
- (Maintenance) Adjust Sidecar & JWT Features
- (Bugfix) Allow run without central service

## [1.4.1](https://github.com/arangodb/kube-arangodb/tree/1.4.1) (2026-01-27)
- (Bugfix) (Platform) Ensure Helm History limit in ArangoPlatformService
- (Feature) Enable DeploymentID Validation in Platform CLI
- (Documentation) Clean Platform Integration Sidecar documentation
- (Bugfix) Disable repeated license calls
- (Maintenance) Fix CVE-2024-25621

## [1.4.0](https://github.com/arangodb/kube-arangodb/tree/1.4.0) (2026-01-20)
- (Feature) Deprecate Dashboard
- (Bugfix) (Platform) Ensure Helm History limit
- (Bugfix) (Platform) Increase MetaStore RF
- (Maintenance) Unify Loggers
- (Feature) Unify API Ports
- (Maintenance) Switch to 2026
- (Feature) Operator SelfSigned CA Management
- (Feature) Init Operator Auth Secret
- (Feature) (Platform) Share gateway resources
- (Bugfix) (Platform) Escape URL in Meta Integration
- (Feature) Unify Webhooks
- (Feature) (Platform) AuthzV1 Integration Service
- (Bugfix) (Platform) Update Chart in case of invalid status
- (Feature) (Platform) Enable Secret Discovery
- (Maintenance) Update Kubernetes Version

## [1.3.4](https://github.com/arangodb/kube-arangodb/tree/1.3.4) (2025-12-22)
- (Feature) Add scrape annotations for ArangoD pods
- (Feature) (Platform) Azure Storage Integration
- (Feature) (Platform) Enable ArangoPlatformService Description pass

## [1.3.3](https://github.com/arangodb/kube-arangodb/tree/1.3.3) (2025-12-02)
- (Bugfix) (Platform) Fix Container Resource Adjustments
- (Bugfix) (Platform) Fix LM CLI Option
- (Bugfix) (Platform) Fix topology for Gateways
- (Feature) (Platform) Dump CLI switch to Services
- (Feature) (Platform) Fix ImagePullSecrets Merge
- (Feature) (Platform) Update Failed Releases

## [1.3.2](https://github.com/arangodb/kube-arangodb/tree/1.3.2) (2025-11-20)
- (Bugfix) (Platform) Increase memory limit for Inventory
- (Feature) (LM) Inventory Generator
- (Feature) (License) Activation CLI
- (Bugfix) (DP) Propagate Timeout Across Subcommands
- (Maintenance) Bump Dependencies
- (Feature) (Platform) EventsV1 Integration
- (Feature) (Platform) Allows to opt out in the Inventory Telemetry 
- (Feature) Simplify Operator ID Process
- (Feature) (License) Activation API Integration
- (Feature) (Platform) Chart & Service Kubernetes Events
- (Feature) (Platform) Registry Secret
- (Bugfix) (Platform) Ensure Inventory picks active leader
- (Bugfix) (Platform) Reload Config on Inventory Change
- (Bugfix) (Platform) Ensure Inventory uses the serving group for license generation
- (Bugfix) (Platform) Installer move to OCI
- (Bugfix) (Platform) Fix Monitoring RBAC
- (Feature) (Platform) Do not require LM during install commands
- (Feature) (Platform) ArangoRoute Redirect
- (Feature) (Platform) Request ID & Header Standardization
- (Feature) (Platform) Install multi type support
- (Bugfix) (Platform) Sort Headers in Envoy

## [1.3.1](https://github.com/arangodb/kube-arangodb/tree/1.3.1) (2025-10-07)
- (Documentation) Add ArangoPlatformStorage Docs & Examples
- (Feature) Enable ML Operator and add required Platform Roles
- (Feature) Helm Lint
- (Bugfix) Helm Lint Indent fix
- (Feature) Add CA Certificates
- (Feature) Chart By Tag filter
- (Feature) Add Gateway Config condition
- (Bugfix) Fix AnyPB Parsing in Meta Service
- (Feature) Add Arch Tolerations
- (Bugfix) Enable Platform Operator on EE Chart
- (Feature) Improve GRPC JSON Handling
- (Bugfix) Fix Operator Pod Resources
- (Feature) (Platform) MetaV1 Integration Tests
- (Feature) (Platform) Gateway UpToDate Condition
- (Documentation) Update Supported Kubernetes Versions
- (Feature) (Platform) Inventory Improvement
- (Feature) (DP) Add Timeout

## [1.3.0](https://github.com/arangodb/kube-arangodb/tree/1.3.0) (2025-08-01)
- (Feature) (Platform) Storage Debug
- (Feature) Extend DebugPackage with Debug files
- (Documentation) Shutdown Debug Feature
- (Documentation) ManualUpgrade Docs
- (Documentation) Add Required & Skip in Docs
- (Feature) (Platform) ECS Storage
- (Bugfix) (Platform) Prevent NPE in case of missing Helm Release
- (Bugfix) Align JWT Discovery
- (Feature) Compact Action
- (DebugPackage) Fetch All logs
- (Feature) (Platform) MetaV1 List Operation
- (Feature) (Platform) Enable HTTP to HTTPS Redirect
- (Bugfix) (Platform) Fix NoAuth Mode
- (Feature) Define OptionalReplace Upgrade Mode option
- (Feature) OptionalReplace Upgrade Mode
- (Feature) Update GoDriver
- (Feature) Use Version Consts
- (Maintenace) 1.3.x Release Preparation
- (Bugfix) Move Helpers to V1Beta1

## [1.2.50](https://github.com/arangodb/kube-arangodb/tree/1.2.50) (2025-07-04)
- (Feature) (Platform) MetaV1 Integration Service
- (Feature) (Platform) Chart Overrides
- (Feature) Parallel Executor
- (Feature) (Platform) Service Handler
- (Feature) (Platform) Service Handler Implementation
- (Feature) (Platform) Packer
- (Feature) Manual Upgrade Mode
- (Feature) (Platform) SchedulerV2 Defaults Revert
- (Bugfix) Enable Probes for Single & Gateway
- (Bugfix) Fix Gateway Probes with Auth Enabled
- (Bugfix) Remove Finalizer from Gateway
- (Bugfix) Add GCP Plugin Support

## [1.2.49](https://github.com/arangodb/kube-arangodb/tree/1.2.49) (2025-06-17)
- (Maintenance) Optimize go.mod
- (Bugfix) Prevent UpToDate Condition changes during Action processing
- (Feature) (Platform) Reorganize Envoy Auth
- (Feature) Ensure Group Service Type
- (Maintenance) Fix Helm & JWT CVE's
- (Feature) (Platform) Improve CLI Values
- (Feature) (Platform) Envoy Cache Introduction
- (Feature) (Platform) OpenID Integration - API Extension
- (Feature) Windows Platform CLI
- (Feature) (Platform) Auth User Creation
- (Maintenance) Add Common Api Import
- (Feature) Previous Pod Logs in DebugPackage
- (Feature) (Platform) Login & Logout Endpoints
- (Feature) (Platform) OpenID Integration
- (Maintenance) Operator Labeling Skip
- (Feature) Optional LocalStorage CRD
- (Bugfix) Fix Checksum Calculation
- (Bugfix) Implement Missing Group Tolerations
- (Feature) (Platform) OpenID Logout Endpoints
- (Maintenance) Grade Doc Field
- (Feature) (Platform) Improve Platform Components names
- (Feature) Extend Shared Types
- (Feature) (Platform) OpenID Refresh Feature

## [1.2.48](https://github.com/arangodb/kube-arangodb/tree/1.2.48) (2025-05-08)
- (Maintenance) Extend Documentation
- (Bugfix) (Platform) Cover NoAuth Case for Identity Service
- (Feature) Add ArangoMember Args
- (Maintenance) Unify References via golangci-linter
- (Feature) Add Default Container Mods
- (Documentation) Improve Charts and Upgrade Documentation
- (Feature) AutoDiscover Operator Access
- (Feature) (Platform) Adjust Gateway timeouts
- (Feature) (Platform) Docs and Installer improvements
- (Feature) Promote RestartPolicy Always Feature
- (Maintenance) Update Dependencies
- (Feature) Backup Retry Until and BackupPolicy Until Propagation feature
- (Bugfix) Improve Profile Tolerations Merge
- (Maintenance) Update Envoy to v1.32.5
- (Maintenance) Generate CRD with Schemas
- (Feature) DebugPackage Improvements
- (Feature) Improve Bootstrap time
- (Feature) Move Condition Actions to Internal
- (Bugfix) Improve Member Failure discovery

## [1.2.47](https://github.com/arangodb/kube-arangodb/tree/1.2.47) (2025-03-28)
- (Bugfix) Use Profile Annotations
- (Bugfix) Improve Wait Procedure on AF
- (Feature) (Platform) Generate GRPC Gateway Code
- (Feature) (Platform) Identity Endpoint
- (Feature) (Platform) Authz V1 Types
- (Maintenance) Allow GRPC Marshal Opts
- (Bugfix) Propagate Gateway Idle Timeout
- (Feature) Update Authz V1 Definitions
- (Feature) (Platform) Add Sharding to the Inventory Endpoint
- (Feature) Emit Default values in Inventory
- (Maintenance) Bump github.com/containerd/containerd to v1.7.27
- (Feature) Rotation Order
- (Maintenance) Coordinator Health issue upgrade procedure
- (Maintenance) Bump github.com/golang-jwt/jwt/v5 to v5.2.2

## [1.2.46](https://github.com/arangodb/kube-arangodb/tree/1.2.46) (2025-02-24)
- (Bugfix) Clean Phase change properly during upgrade

## [1.2.45](https://github.com/arangodb/kube-arangodb/tree/1.2.45) (2025-02-21)
- (Feature) (Platform) Inventory as Proto
- (Docs) Update Refs
- (Feature) Expose Agency Shard Details
- (Maintenance) Bump Go to 1.23.6, Kubernetes to 1.31.5 and other dependencies
- (Feature) (Platform) Inventory Cluster details
- (Feature) (Platform) CLI
- (Bugfix) Fix Condition name
- (Bugfix) Add missing ArangoDeployment ExternalAccess Managed Type definition
- (Feature) Agency DBServer Discovery
- (Bugfix) Fix Manifests
- (Bugfix) Agency Cache Reload
- (Feature) Allow to continue if ResignServer job is gone
- (Feature) UpgradeByReplace Flow
- (Feature) (Platform) ArangoRoute Timeout option
- (Feature) Delay Action
- (Feature) MigrateMember Action
- (Maintenance) Ensure Enum in the UpgradeMode Enum Schema
- (Feature) Enforce UpgradeByReplace operation by default for ArangoDB from 3.12.2/3 to 3.12.4+
- (Documentation) Index Sorting Order Issues

## [1.2.44](https://github.com/arangodb/kube-arangodb/tree/1.2.44) (2025-02-03)
- (Maintenance) Kubernetes 1.31.1 libraries
- (Feature) Helm Client Support
- (Feature) Helm Client Extension
- (Feature) (Integration) SchedulerV2 Definition
- (Maintenance) Proto Lint
- (Feature) (Integration) SchedulerV2
- (Feature) (Integration) Basic Envs
- (Maintenance) Inspector Generics
- (Bugfix) Fix Gateway Options
- (Feature) StorageV2 Integration Service Definition
- (Feature) AWS Client
- (Feature) (Platform) Storage V1Alpha1
- (Feature) StorageV2 Integration Service Implementation
- (Feature) (Platform) Storage V1Alpha1 RC
- (Feature) (Networking) ArangoRotue WebSocket Support
- (Feature) (Scheduler) Helm Driver Param
- (Feature) (Integration) Services Endpoint
- (Feature) (Platform) Storage
- (Maintenance) Extract GRPC Client Package
- (Feature) (Platform) Chart
- (Feature) (Scheduler) Deployment Scale Functionality
- (Feature) (Platform) Chart Integration
- (Maintenance) Switch to google.golang.org/protobuf
- (Feature) Add DebugPackage to the OPS Binary
- (Feature) (Networking) ArangoRoute Protocol
- (Feature) (Platform) Platform Requirements support
- (Improvement) Drop slash requirement from ArangoRoute
- (Feature) (Networking) Pass through Server Header
- (Feature) (Platform) Shutdown migration to CE
- (Feature) (Scheduler) Shutdown Integration
- (Feature) CertManager Integration
- (Feature) (Networking) Gateway Options sync
- (Feature) Webhooks
- (Feature) (Platform) Add CA Integration propagation
- (Maintenance) Use GoPretty for the Documentation
- (Maintenance) Bump Kubernetes dependency to 1.31.2
- (Documentation) Remove Interactive args for the DebugPackage command
- (Maintenance) PropagationMode Enum docs
- (Feature) Deprecate AF Mode
- (Maintenance) Switch License to 2025
- (Feature) Migrate Storage V1 to CE
- (Feature) Improve Helm Chart Manager
- (Bugfix) (Platform) Proper Path handler in StorageV2
- (Feature) Helm Chart Values merge methods
- (Feature) (Platform) Expose Route Name via Header
- (Feature) (Platform) Route Upstream Timeout
- (Maintenance) Fix CRD Generation and golangci version
- (Feature) (ML) Allow to use PlatformStorage
- (Maintenance) Bump Go Image to 1.22.11
- (Feature) Split Helm and KClient
- (Bugfix) Fix ArangoRoute Target switch in case of temporary error
- (Bugfix) Fix IntOrString Schema Type
- (Feature) Enable Operator Handler StackTraces
- (Feature) Add spec validation for MLExtension

## [1.2.43](https://github.com/arangodb/kube-arangodb/tree/1.2.43) (2024-10-14)
- (Feature) ArangoRoute CRD
- (Feature) ArangoRoute Operator
- (Feature) Add Kubernetes Services for Group
- (Bugfix) Fix Networking Client
- (Feature) ConfigMap Inspector
- (Feature) Envoy Image Layer
- (Feature) Add ArangoDeployment ServerGroupType
- (Feature) ServerGroup Pointer
- (Feature) Envoy AuthV3 Integration
- (Maintenance) Switch to ubuntu:24.04 base image
- (Feature) Gateway Group for ArangoDeployment
- (Feature) Gateway config loader
- (Feature) ConfigV1 Integration Service
- (Feature) Integration Service Authentication
- (Improvement) Better panic handling
- (Feature) PongV1 Integration Service
- (Feature) Custom Gateway image
- (Bugfix) Fix race condition in ArangoBackup
- (Feature) Improve Gateway Config gen
- (Feature) Integration Service TLS
- (Feature) (Gateway) SNI and Authz support
- (Maintenance) Bump Examples to ArangoDB 3.12
- (Feature) (Gateway) ArangoDB JWT Auth Integration
- (Feature) Scheduler Handler
- (Feature) (Gateway) ArangoDB Auth Token
- (Feature) (Gateway) Dynamic Configuration
- (Feature) DebugPackage ArangoRoutes
- (Feature) (Scheduler) Add Status Conditions
- (Bugfix) Versioning Alignment
- (Feature) (Scheduler) Merge Strategy
- (Feature) (Networking) Endpoints Destination
- (Improvement) Improve Metrics Handling
- (Feature) (Scheduler) Create Integration Profile
- (Feature) (Scheduler) Additional types
- (Feature) Alternative Upgrade Order Feature
- (Feature) (Scheduler) SchedV1 Integration

## [1.2.42](https://github.com/arangodb/kube-arangodb/tree/1.2.42) (2024-07-23)
- (Maintenance) Go 1.22.4 & Kubernetes 1.29.6 libraries
- (Feature) Fix CRD Schema types
- (Bugfix) Adjust Prometheus Monitor labels
- (Feature) Expose HTTP Client Config
- (Bugfix) MarkedToRemove Condition Check
- (Bugfix) Fix HTTP Client NPE
- (Documentation) Update Supported K8S Versions and Charts

## [1.2.41](https://github.com/arangodb/kube-arangodb/tree/1.2.41) (2024-05-24)
- (Maintenance) Bump Prometheus API Version
- (Bugfix) Prevent unexpected rotation in case of SecurityContext change
- (Bugfix) Ensure PDB is created
- (Bugfix) Fix Schema Apply Checksum
- (Bugfix) Use MD5 instead of SHA256 for CRD Checksums
- (Feature) (ML) Unify API
- (Feature) (ML) Add TLS Secrets
- (Feature) (ML) Allow to change API port
- (Feature) (ML) Enable TLS
- (Feature) (ML) Release V1Beta1 API
- (Maintenance) Update Go to 1.22.3
- (Feature) (Analytics) GAE Integration
- (Feature) (Analytics) Enable TLS and Service
- (Feature) (ML) Unify Integration Sidecar
- (Feature) (Analytics) Metadata
- (Feature) (Analytics) StatefulSet
- (Feature) Imported ArangoBackup Cleanup
- (Feature) Global Metrics

## [1.2.40](https://github.com/arangodb/kube-arangodb/tree/1.2.40) (2024-04-10)
- (Feature) Add Core fields to the Scheduler Container Spec
- (Feature) Add Metadata fields to the Scheduler Pod Spec
- (Feature) Extend Backup Details in DebugPackage
- (Feature) (ML) Use Scheduler API
- (Feature) (Scheduler) Introduce Scheduler CRD
- (Feature) Discover Namespace in DebugPackage from K8S
- (Feature) Expose Force CRD Install option
- (Maintenance) Move Container utils functions
- (Feature) ArangoProfile Selectors
- (Bugfix) Remove ImagePullSecrets Reference from Container
- (Feature) DebugPackage ArangoProfiles
- (Feature) Scheduler CLI
- (Feature) Parametrize ForceDelete timeout
- (Feature) Scheduler BatchJob Integration Definition
- (Feature) Scheduler CronJob Integration Definition
- (Feature) Scheduler BatchJob Integration Service
- (Maintenance) Update Go to 1.22.2
- (Feature) Object Checksum
- (Bugfix) Use Rendered Spec in case of scheduling compare
- (Feature) Parametrize Scheduling Graceful Duration
- (Bugfix) Change Accepted Spec Propagation
- (Bugfix) Pass SecurityContext Pod Settings for SELinux and Seccomp
- (Feature) Add ScheduleSpecChanged Condition

## [1.2.39](https://github.com/arangodb/kube-arangodb/tree/1.2.39) (2024-03-11)
- (Feature) Extract Scheduler API
- (Bugfix) Fix Image Discovery
- (Bugfix) Fix Resources Copy mechanism to prevent invalid pod creation
- (Bugfix) Wait for ImageStatus in ImageDiscover
- (Bugfix) Fix Image Error Propagation
- (Feature) JobScheduler Coverage
- (Feature) JobScheduler Volumes, Probes, Lifecycle and Ports integration
- (Feature) Merge ArangoDB Usage Metrics
- (Bugfix) Check Connection to the ArangoDB before creating Backup
- (Feature) Deployment & Members Condition metrics
- (Maintenance) Update Go to 1.21.8 & Dependencies
- (Feature) (ArangoBackup) Propagate message during retries
- (Bugfix) Fix ActiveFailover Mode
- (Maintenance) Update K8S API to 1.29.2 

## [1.2.38](https://github.com/arangodb/kube-arangodb/tree/1.2.38) (2024-02-22)
- (Feature) Extract GRPC Server
- (Feature) Extract Integration Service
- (Documentation) Move ML Extension example under "CRD overview"
- (Feature) Authentication Service V1
- (Feature) Authorization Service V0

## [1.2.37](https://github.com/arangodb/kube-arangodb/tree/1.2.37) (2024-01-22)
- (Documentation) Improve documentation rendering for GitHub Pages
- (Maintenance) Reduce binary size
- (Maintenance) Update Features Description, Supported K8S Versions and K8S Dependency to 1.28.5
- (Feature) (ML) Featurization Job Type
- (Bugfix) Don't abort plan in case of optional action timeout
- (Documentation) Use relative links for generated docs
- (Improvement) Change default logging level to info. Add --log.sampling (default true). Adjust log levels.
- (Maintenance) Bump Go to 1.21.6
- (Bugfix) Enable LazyLoader for CRD & CRD Schemas
- (Feature) (ML) Restore ReadinessProbe for ML Storage sidecar
- (Feature) AutoDelete for ArangoBackup

## [1.2.36](https://github.com/arangodb/kube-arangodb/tree/1.2.36) (2024-01-08)
- (Documentation) Improvements and fixes for rendered documentation (GH pages)
- (Feature) License Manager
- (Improvement) Use Async mode for backup creation
- (Feature) (ML) CRD
- (Bugfix) Proper handling of --agency.retries argument
- (Documentation) Do not use field type name for field URL hash
- (Maintenance) Bump Go to 1.20.11
- (Feature) License ArangoDeployment Fetcher
- (Feature) K8S Resources Compare Generic
- (Feature) Add support for CRD validation schemas
- (Bugfix) Fix Replaced Member Zone during Replace operation
- (Feature) (ML) Handlers
- (Feature) Add P0 Compare Func
- (Bugfix) Handle optional taints for Storage Operator
- (Bugfix) Fix Early Connections for 3.10+
- (Maintenance) yamlfmt as CI Step
- (Maintenance) Expose Context in OperatorV2 Item Handler
- (Feature) Improve K8S Mock for UT
- (Feature) (ML) Introduce basic Conditions
- (Improvement) Raise memory requests for init containers to 50mi
- (Feature) (ML) Metadata Service Implementation
- (Feature) License Manager for ML Deployment
- (Feature) (ML) Storage S3 sidecar implementation
- (Feature) TLS CA Secret Key
- (Refactoring) Extract Resource Helpers
- (Feature) (ML) Extension Storage Condition
- (Improvement) (ML) Switch to fsnotify for file watching for MacOS support
- (Feature) (ML) Unify Images, Resources and Lifecycle
- (Improvement) (ML) CronJob status update
- (Improvement) (ML) Job Sidecar Shutdown
- (Feature) (ML) Handler for Extension StatefulSet and Service
- (Feature) (ML) Pod & Container Config
- (Improvement) (ML) BatchJob status update
- (Feature) (ML) Multi DB Settings
- (Feature) (ML) Port adjustments
- (Feature) (ML) Support for deployments with JWT auth enabled
- (Feature) (ML) GPU Jobs
- (Feature) (ML) Container Envs
- (Feature) Pass Arguments to ID Group
- (Documentation) (ML) Minimal docs with examples how to deploy ArangoMLExtension
- (Feature) Add --deployment.feature.init-containers-upscale-resources (default enabled)

## [1.2.35](https://github.com/arangodb/kube-arangodb/tree/1.2.35) (2023-11-06)
- (Maintenance) Update go-driver to v1.6.0, update IsNotFound() checks
- (Improvement) Print assigned node name to log and condition message when pod is scheduled
- (Maintenance) Remove obsolete docs, restructure for better UX, generate index files
- (Feature) Add `spec.upgrade.debugLog` option to configure upgrade container logging
- (Documentation) Move documentation from ArangoDB into this repo, update and improve structure
- (Documentation) Update ArangoDeployment CR auto-generated docs
- (Documentation) Update ArangoBackup and ArangoBackupPolicy CR auto-generated docs
- (Bugfix) Fix missing Pod Status case in the RuntimeContainerImageUpdateAction
- (Documentation) Update ArangoDeploymentReplication and ArangoLocalStorage CR auto-generated docs
- (Feature) Member Memory Reservation
- (Documentation) Update ArangoDeploymentReplication and ArangoLocalStorage CR auto-generated docs
- (Feature) Add ArangoMember Message and extend ArangoMember CRD
- (Documentation) Use OpenAPI-compatible type names in docs
- (Improvement) Use agency cache lock in metrics exporter
- (Maintenance) Remove `scale_down_candidate` annotation
- (Maintenance) Extract CalculateMemoryReservation function into ArangoDeployment Group Spec

## [1.2.34](https://github.com/arangodb/kube-arangodb/tree/1.2.34) (2023-10-16)
- (Bugfix) Fix make manifests-crd-file command
- (Improvement) Allow tcp:// and ssl:// protocols in endpoints for members
- (Maintenance) Reorganize package imports / move common code to separate repos
- (Maintenance) Remove support for RELATED_IMAGE_UBI, RELATED_IMAGE_DATABASE and RELATED_IMAGE_METRICSEXPORTER env vars
- (Bugfix) Fix numactl options
- (Maintenance) Bump Go to 1.20.10
- (Bugfix) Fix ArangoBackup Create Backoff & ArangoBackupPolicy propagation
- (Maintenance) Add IndexMethod Documentation
- (Bugfix) Fix VersionCheck args propagation
- (Feature) EnforcedResignLeadership action
- (Maintenance) Make scale_down_candidate annotation obsolete
- (Bugfix) Fix ResignJob ID propagation
- (Bugfix) Allow shards with RF1 in EnforcedResignLeadership action
 
## [1.2.33](https://github.com/arangodb/kube-arangodb/tree/1.2.33) (2023-09-27)
- (Maintenance) Bump golang.org/x/net to v0.13.0
- (Feature) PVCResize action concurrency limit
- (Feature) Optional Assertions
- (Feature) Deprecate Actions
- (Bugfix) Debug mode
- (Improvement) Switch to Lease API
- (Bugfix) Fix Member Terminating state discovery
- (Bugfix) Fix CRD yaml (chart)
- (Bugfix) (EE) Fix MemberMaintenance Context and ClusterMaintenance discovery
- (Feature) Add proper Prometheus endpoint compression + 204 response code
- (Feature) Reconciliation Loop Interval option
- (Bugfix) Fix GZIP encoding in case of small responses
- (Bugfix) Fix PVC Rotation Discovery
- (Feature) Allow to pass EphemeralStorage Resource to the Pods
- (Feature) Add basic metrics for ArangoDeploymentReplication CR
- (Bugfix) Use ArangoMember as owner reference for syncmaster secrets instead of Deployment
- (Improvement) Remove PodSchedulingFailure condition instead of setting to false, restart pod if it could not be scheduled
- (Feature) Add ArangoMember overrides
- (Feature) ArangoMember Removal Priority
- (Feature) Add --deployment.feature.init-containers-copy-resources (default enabled)
- (Feature) Add maxBackups option to ArangoBackupPolicy
- (Improvement) Better detection for AllInSync condition for DC2DC sync status
- (Bugfix) Fix resource propagation to InitContainers

## [1.2.32](https://github.com/arangodb/kube-arangodb/tree/1.2.32) (2023-08-07)
- (Feature) Backup lifetime - remove Backup once its lifetime has been reached
- (Feature) Add Feature dependency
- (Feature) Run secured containers as a feature
- (Feature) Expose core.PodSecurityContext Sysctl options
- (Bugfix) Skip Collection check for missing Database
- (Feature) Abort resignation of leadership when DB server is restarted
- (Feature) Numactl Options
- (Maintenance) Bump K8S Version to 1.23.17
- (Maintenance) Bump K8S Version to 1.24.16
- (Maintenance) Bump K8S Version to 1.25.12
- (Maintenance) Bump Go to 1.20.7

## [1.2.31](https://github.com/arangodb/kube-arangodb/tree/1.2.31) (2023-07-14)
- (Improvement) Block traffic on the services if there is more than 1 active leader in ActiveFailover mode
- (Improvement) Improve master endpoint validation.
- (Feature) Agency Improvements
- (Bugfix) Fix agency timeout
- (Improvement) Extract Agency Timeout
- (Feature) Rebalancer V2
- (Bugfix) Fix for ContextExceeded error during backup upload
- (Feature) Version Check V2
- (Bugfix) Disable VersionCheck V2 by default
- (Bugfix) Fix Rebalancer V2 Job (From/To)

## [1.2.30](https://github.com/arangodb/kube-arangodb/tree/1.2.30) (2023-06-16)
- (Feature) AgencyCache Interface
- (Feature) Agency Cache Poll EE Extension
- (Feature) Metrics Counter
- (Feature) Requests Bytes Counter
- (Feature) Agency Poll System
- (Bugfix) (CE) Agency Lock bugfix

## [1.2.29](https://github.com/arangodb/kube-arangodb/tree/1.2.29) (2023-06-08)
- (Maintenance) Add govulncheck to pipeline, update golangci-linter
- (Feature) Agency Cache memory usage reduction
- (Bugfix) (LocalStorage) Add feature to pass ReclaimPolicy from StorageClass to PersistentVolumes

## [1.2.28](https://github.com/arangodb/kube-arangodb/tree/1.2.28) (2023-06-05)
- (Feature) ArangoBackup create retries and MaxIterations limit
- (Feature) Add Reason in OOM Metric
- (Feature) PersistentVolume Inspector
- (Bugfix) Discover Arango image during ID phase
- (Feature) PV Unschedulable condition
- (Feature) Features startup logging
- (Maintenance) Generics for type handling
- (Bugfix) Fix creating sync components with EA type set to Managed and headless svc
- (Feature) Check if Volume with LocalStorage is missing
- (Feature) Add allowConcurrent option to ArangoBackupPolicy
- (Feature) Allow to recreate Local volumes

## [1.2.27](https://github.com/arangodb/kube-arangodb/tree/1.2.27) (2023-04-27)
- (Feature) Add InSync Cache
- (Feature) Force Rebuild Out Synced Shards

## [1.2.26](https://github.com/arangodb/kube-arangodb/tree/1.2.26) (2023-04-18)
- (Bugfix) Fix manual overwrite for ReplicasCount in helm
- (Bugfix) Fix for ArangoTask list error
- (Improvement) Deprecate Endpoint field in ArangoDeployment

## [1.2.25](https://github.com/arangodb/kube-arangodb/tree/1.2.25) (2023-04-07)
- (Feature) Add Generics & Drop policy/v1beta1 support
- (Feature) Add Kubernetes Client logger
- (Feature) CreationFailed ArangoMember Phase
- (Bugfix) Fix Rebalancer NPE in case if member is missing in Status
- (Feature) SilentRotation High plan
- (Improvement) Update arangosync-client package for new API capabilities and better HTTP handling
- (Maintenance) Fix generated license dates
- (Improvement) Reduce CI on Commit Travis runs
- (Maintenance) Add license range rewrite command
- (Feature) Optional Action
- (Maintenance) Add & Enable YAML Linter
- (Feature) Optional ResignLeadership Action
- (Feature) Improve CRD Management and deprecate CRD Chart
- (Bugfix) Fix invalid Timeout calculation in case of ActionList
- (Feature) Optional JSON logger format
- (Improvement) Change Operator default ReplicasCount to 1
- (Maintenance) Change MD content injection method
- (Maintenance) Generate README Platforms
- (Improvement) Cleanout calculation - picks members with the lowest number of shards
- (Improvement) Add new field to CR for more precise calculation of DC2DC replication progress
- (Maintenance) Bump GO Modules
- (Feature) Optional Graceful Restart
- (Maintenance) Manual Recovery documentation
- (Feature) Headless DNS CommunicationMethod

## [1.2.24](https://github.com/arangodb/kube-arangodb/tree/1.2.24) (2023-01-25)
- (Bugfix) Fix deployment creation on ARM64
- (DebugPackage) Add Agency Dump & State
- (Bugfix) Fix After leaked GoRoutines
- (Bugfix) Ensure proper ArangoDeployment Spec usage in ArangoSync

## [1.2.23](https://github.com/arangodb/kube-arangodb/tree/1.2.23) (2023-01-12)
- (Bugfix) Remove PDBs if group count is 0
- (Feature) Add SpecPropagated condition
- (Bugfix) Recover from locked ShuttingDown state
- (Feature) Add tolerations runtime rotation
- (Feature) Promote Version Check Feature
- (Bugfix) Ensure PDBs Consistency
- (Bugfix) Fix LocalStorage WaitForFirstConsumer mode
- (Bugfix) Fix Tolerations propagation in case of toleration removal

## [1.2.22](https://github.com/arangodb/kube-arangodb/tree/1.2.22) (2022-12-13)
- (Bugfix) Do not manage ports in managed ExternalAccess mode

## [1.2.21](https://github.com/arangodb/kube-arangodb/tree/1.2.21) (2022-12-13)
- (Improvement) Bump dependencies
- (Documentation) (1.3.0) EE & CE Definitions
- (Improvement) Arango Kubernetes Client Mod Implementation
- (Refactoring) Extract kerrors package
- (Refactoring) Extract Inspector Definitions package
- (Bugfix) Fix PDBs Version discovery
- (Feature) Agency ArangoSync State check
- (Improvement) Parametrize Make tools
- (Bugfix) Fix V2Alpha1 Generator
- (Feature) Create Internal Actions and move RebalancerGenerator
- (Dependencies) Bump K8S Dependencies to 1.22.15
- (Bugfix) Unlock broken inspectors
- (Debug) Allow to send package to stdout
- (Improvement) ArangoDB image validation (=>3.10) for ARM64 architecture
- (Improvement) Use inspector for ArangoMember
- (DebugPackage) Collect logs from pods
- (Bugfix) Move Agency CommitIndex log message to Trace
- (Feature) Force delete Pods which are stuck in init phase
- (Bugfix) Do not tolerate False Bootstrap condition in UpToDate evaluation
- (Improvement) Don't serialize and deprecate two DeploymentReplicationStatus fields
- (Improvement) Improve error message when replication can't be configured
- (Bugfix) Fix License handling in case of broken license secret
- (Bugfix) Check ArangoSync availability without checking healthiness
- (Improvement) Add Anonymous Inspector mods
- (Improvement) Do not check checksums for DeploymentReplicationStatus.IncomingSynchronization field values
- (Improvement) Add ServerGroup details into ServerGroupSpec
- (Improvement) Add Resource kerror Type
- (Bugfix) Do not block reconciliation in case of Resource failure
- (Improvement) Multi-arch support for ID member
- (Feature) Allow to change Pod Network and PID settings
- (Feature) Pre OOM Abort function
- (Bugfix) Fix ErrorArray String function
- (Feature) Switch services to Port names
- (Feature) Configurable ArangoD Port
- (Feature) Allow to exclude metrics
- (Bugfix) Do not stop Sync if Synchronization is in progress
- (Bugfix) Wait for Pod to be Ready in post-restart actions
- (Bugfix) Prevent Runtime update restarts
- (Bugfix) Change member port discovery
- (Feature) Do not change external service ports
- (Bugfix) Fix Operator Debug mode
- (Bugfix) Ensure NodePort wont be duplicated
- (Bugfix) Remove finalizer during sidecar update

## [1.2.20](https://github.com/arangodb/kube-arangodb/tree/1.2.20) (2022-10-25)
- (Feature) Add action progress
- (Feature) Ensure consistency during replication cancellation
- (Feature) Add annotation to change architecture of a member
- (Bugfix) Prevent Member Maintenance Error log
- (Feature) ID ServerGroup
- (Bugfix) Propagate Lifecycle Mount
- (Feature) PVC Member Status info
- (Feature) Respect ToBeCleanedServers in Agency
- (Improvement) Unify K8S Error Handling
- (Feature) Remove stuck Pods
- (Bugfix) Fix Go routine leak
- (Feature) Extend Pod Security context
- (Improvement) Update DeploymentReplicationStatus on configuration error
- (Feature) Pod Scheduled condition

## [1.2.19](https://github.com/arangodb/kube-arangodb/tree/1.2.19) (2022-10-05)
- (Bugfix) Prevent changes when UID is wrong

## [1.2.18](https://github.com/arangodb/kube-arangodb/tree/1.2.18) (2022-09-28)
- (Feature) Define Actions PlaceHolder
- (Feature) Add Member Update helpers
- (Feature) Active Member condition
- (Bugfix) Accept Initial Spec
- (Bugfix) Prevent LifeCycle restarts
- (Bugfix) Change SyncWorker Affinity to Soft
- (Feature) Add HostAliases for Sync
- (Bugfix) Always stop Sync if disabled
- (Bugfix) Fix checksum of accepted spec

## [1.2.17](https://github.com/arangodb/kube-arangodb/tree/1.2.17) (2022-09-22)
- (Feature) Add new field to DeploymentReplicationStatus with details on DC2DC sync status=
- (Feature) Early connections support
- (Bugfix) Fix and document action timeouts
- (Feature) Propagate sidecars' ports to a member's service
- (Debug Package) Initial commit
- (Feature) Detach PVC from deployment in Ordered indexing method
- (Feature) OPS Alerts
- (Feature) ScaleDown Candidate

## [1.2.16](https://github.com/arangodb/kube-arangodb/tree/1.2.16) (2022-09-14)
- (Feature) Add ArangoDeployment ServerGroupStatus
- (Feature) (EE) Ordered Member IDs
- (Refactor) Deprecate ForeachServerGroup, ForeachServerInGroups and ForServerGroup functions and refactor code accordingly
- (Feature) Add new GRPC and HTTP API
- (Feature) Add new API endpoints to allow getting and setting operator logging level
- (Bugfix) Memory leaks due to incorrect time.After function usage
- (Feature) Add startup probe for coordinators
- (Feature) Use only connections for healthy members
- (Feature) Set condition to shrink agent volume size
- (Bugfix) Check serving servers
- (Documentation) Add docs on setting timezone for containers
- (Bugfix) Ensure that client cache is initialized before using it
- (Feature) (DBServer Maintenance) Agency adjustments
- (Logging) Internal client trace
- (QA) Member maintenance feature
- (Feature) Extract Pod Details
- (Feature) Add Timezone management
- (Bugfix) Always recreate DBServers if they have a leader on it.
- (Feature) Immutable spec
- (Bugfix) Proper agent cleanout
- (Bugfix) Fix ClusterScaling integration
- (Feature) Sensitive information protection
- (Bugfix) Propagate SecurityContext to the ID Containers
- (Bugfix) Fix for enabling all features
- (Feature) Propagate feature and predefined env variables to members
 
## [1.2.15](https://github.com/arangodb/kube-arangodb/tree/1.2.15) (2022-07-20)
- (Bugfix) Ensure pod names not too long
- (Refactor) Use cached member's clients
- (Feature) Move PVC resize action to high-priority plan
- (Feature) Remove forgotten ArangoDB jobs during restart
- (Feature) Add support for managed services
- (Feature) Recreation member in the high plan
- (Feature) Add 'crd install' subcommand
- (Bugfix) Fix `internal` metrics mode
- (Bugfix) Create agency dump if auth is disabled
- (Bugfix) Prevent deployment removal in case of invalid K8S API response

## [1.2.14](https://github.com/arangodb/kube-arangodb/tree/1.2.14) (2022-07-14)
- (Feature) Add ArangoSync TLS based rotation
- (Bugfix) Fix labels propagation
- (Feature) Add `ArangoDeployment` CRD auto-installer
- (Feature) Add `ArangoMember` CRD auto-installer
- (Feature) Add `ArangoBackup` CRD auto-installer
- (Feature) Add `ArangoBackupPolicy` CRD auto-installer
- (Feature) Add `ArangoJob` CRD auto-installer
- (Feature) Add RestartPolicyAlways to ArangoDeployment in order to restart ArangoDB on failure
- (Feature) Set a leader in active fail-over mode
- (Feature) Use policy/v1 instead policy/v1beta1
- (Feature) OPS CLI with Arango Task
- (Bugfix) Allow ArangoBackup Creation during Upload state
- (Hotfix) Fix `ArangoDeployment` SubResource in CRD auto-installer
- (Bugfix) Fix Operator Logger NPE
- (Bugfix) Fix License RAW value discovery
- (Refactor) Optimize go.mod entries
- (Feature) Add `ArangoLocalStorage` CRD auto-installer
- (Feature) Add `ArangoDeploymentReplication` CRD auto-installer
- (Bugfix) Allow missing `token` key in License secret
- (Feature) Unify agency access
- (Feature) Change DBServer Cleanup Logic
- (Feature) Set Logger format
- (Bugfix) Ensure Wait actions to be present after AddMember
- (Documentation) Refactor metrics (Part 1)
- (Bugfix) Extend Agency HealthCheck for replace
- (Bugfix) Allow to remove resources (CPU & Memory) on the managed pods
- (Bugfix) Add DistributeShardsLike support
- (Feature) Member restarts metric
- (Bugfix) Infinite loop fix in ArangoD AsyncClient
- (Bugfix) Add Panic Handler
- (Bugfix) Unify yaml packages

## [1.2.13](https://github.com/arangodb/kube-arangodb/tree/1.2.13) (2022-06-07)
- (Bugfix) Fix arangosync members state inspection
- (Feature) (ACS) Improve Reconciliation Loop
- (Bugfix) Allow missing Monitoring CRD
- (Feature) (ACS) Add Resource plan
- (Feature) Allow raw json value for license token-v2
- (Update) Replace `beta.kubernetes.io/arch` to `kubernetes.io/arch` in Operator Chart
- (Feature) Add operator shutdown handler for graceful termination
- (Feature) Add agency leader discovery
- (Feature) Add `ACSDeploymentSynced` condition type and fix comparison of `SecretHashes` method
- (Feature) Add agency leader service
- (Feature) Add HostPath and PVC Volume types and allow templating
- (Feature) Replace mod

## [1.2.12](https://github.com/arangodb/kube-arangodb/tree/1.2.12) (2022-05-10)
- (Feature) Add CoreV1 Endpoints Inspector
- (Feature) Add Current ArangoDeployment Inspector
- (Refactor) Anonymous inspector functions
- (Feature) Recursive OwnerReference discovery
- (Maintenance) Add check make targets
- (Feature) Create support for local variables in actions.
- (Feature) Support for asynchronous ArangoD resquests.
- (Feature) Change Restore in Cluster mode to Async Request

## [1.2.11](https://github.com/arangodb/kube-arangodb/tree/1.2.11) (2022-04-30)
- (Bugfix) Orphan PVC are not removed
- (Bugfix) Remove LocalStorage Deadlock
- (Bugfix) Skip arangosync members state inspection checks
- (Feature) Add LocalStorage DaemonSet Priority support

## [1.2.10](https://github.com/arangodb/kube-arangodb/tree/1.2.10) (2022-04-27)
- (Feature) Allow configuration for securityContext.runAsUser value
- (Bugfix) Fix Satellite collections in Agency
- (Bugfix) Fix backup creation timeout
- (Bugfix) ArangoSync port fix
- (Bugfix) Fix GetClient lock system
- (Feature) Backup InProgress Agency key discovery
- (Feature) Backup & Maintenance Conditions
- (Bugfix) Disable member removal in case of health failure
- (Bugfix) Reorder Topology management plan steps
- (Feature) UpdateInProgress & UpgradeInProgress Conditions
- (Bugfix) Fix Maintenance switch and HotBackup race
- (Bugfix) Fix Maintenance Condition typo

## [1.2.9](https://github.com/arangodb/kube-arangodb/tree/1.2.9) (2022-03-30)
- (Feature) Improve Kubernetes clientsets management
- Migrate storage-operator CustomResourceDefinition apiVersion to apiextensions.k8s.io/v1
- (Feature) Add CRD Installer
- (Bugfix) Assign imagePullSecrets to LocalStorage
- (Update) Bump K8S API to 1.21.10
- (Feature) (ACS) Add ACS handler
- (Feature) Allow to restart DBServers in cases when WriteConcern will be satisfied
- (Feature) Allow to configure action timeouts
- (Feature) (AT) Add ArangoTask API
- (Bugfix) Fix NPE in State fetcher
- (Refactor) Configurable throttle inspector
- (Bugfix) Skip Replace operation on DBServer if they need to be scaled down
- (Feature) Upgrade procedure steps
- (Refactor) Remove API and Core cross-dependency
- (Bugfix) Allow to have nil architecture (NPE fix)

## [1.2.8](https://github.com/arangodb/kube-arangodb/tree/1.2.8) (2022-02-24)
- Do not check License V2 on Community images
- Add status.members.<group>.
- Don't replace pod immediately when storage class changes
- Define MemberReplacementRequired condition
- Remove pod immediately when annotation is turned on
- (ARM64) Add support for ARM64 enablement
- (Cleanup) Reorganize main reconciliation context
- (Bugfix) Unreachable condition
- (Feature) Allow to disable external port (sidecar managed connection)
- (Bugfix) Fix 3.6 -> 3.7 Upgrade procedure
- (Bugfix) Add missing finalizer
- (Bugfix) Add graceful to kill command
- (Bugfix) Add reachable condition to deployment. Mark as UpToDate only of cluster is reachable.
- (Bugfix) Add toleration's for network failures in action start procedure

## [1.2.7](https://github.com/arangodb/kube-arangodb/tree/1.2.7) (2022-01-17)
- Add Plan BackOff functionality
- Fix Core InitContainers check
- Remove unused `status.members.<group>.sidecars-specs` variable
- Keep only recent terminations
- Add endpoint into member status
- Add debug mode (Golang DLV)
- License V2 for ArangoDB 3.9.0+
- Add ArangoClusterSynchronization v1 API
- Add core containers names to follow their terminations
- Add ArangoJob and Apps Operator
- Use Go 1.17
- Add metrics for the plan actions
- Add ArangoClusterSynchronization Operator
- Update licenses
- Fix restart procedure in case of failing members
- Fix status propagation race condition

## [1.2.6](https://github.com/arangodb/kube-arangodb/tree/1.2.6) (2021-12-15)
- Add ArangoBackup backoff functionality
- Allow to abort ArangoBackup uploads by removing spec.upload
- Add Agency Cache internally
- Add Recovery during PlanBuild operation
- Fix Exporter in Deployments without authentication
- Allow to disable ClusterScalingIntegration and add proper Scheduled label to pods
- Add additional timeout parameters and kubernetes batch size
- Limit parallel Backup uploads
- Bugfix - Adjust Cluster Scaling Integration logic

## [1.2.5](https://github.com/arangodb/kube-arangodb/tree/1.2.5) (2021-10-25)
- Split & Unify Lifecycle management functionality
- Drop support for ArangoDB <= 3.5 (versions already EOL)
- Add new admin commands to fetch agency dump and agency state
- Add Graceful shutdown as finalizer (supports kubectl delete)
- Add Watch to Lifecycle command
- Add Topology Discovery
- Add Support for StartupProbe
- Add ARM64 support for Operator Docker image
- Add ALPHA Rebalancer support

## [1.2.4](https://github.com/arangodb/kube-arangodb/tree/1.2.4) (2021-10-22)
- Replace `beta.kubernetes.io/arch` Pod label with `kubernetes.io/arch` using Silent Rotation
- Add "Short Names" feature
- Switch ArangoDB Image Discovery process from Headless Service to Pod IP
- Fix PVC Resize for Single servers
- Add Topology support
- Add ARANGODB_ZONE env to Topology Managed pods
- Add "Random pod names" feature
- Rotate TLS Secrets on ALT Names change

## [1.2.3](https://github.com/arangodb/kube-arangodb/tree/1.2.3) (2021-09-24)
- Update UBI Image to 8.4
- Fix ArangoSync Liveness Probe
- Allow runtime update of Sidecar images
- Allow Agent recreation with preserved IDs
- The internal metrics exporter can not be disabled
- Changing the topics' log level without restarting the container.
  When the topic is removed from the argument list then it will not 
  be turned off in the ArangoDB automatically.
- Allow to customize SchedulerName inside Member Pod
- Add Enterprise Edition support

## [1.2.2](https://github.com/arangodb/kube-arangodb/tree/1.2.2) (2021-09-09)
- Update 'github.com/arangodb/arangosync-client' dependency to v0.7.0
- Add HighPriorityPlan to ArangoDeployment Status
- Add Pending Member phase
- Add Ephemeral Volumes for apps feature
- Check if the DB server is cleaned out.
- Render Pod Template in ArangoMember Spec and Status
- Add Pod PropagationModes
- Fix MemberUp action for ActiveFailover

## [1.2.1](https://github.com/arangodb/kube-arangodb/tree/1.2.1) (2021-07-28)
- Fix ArangoMember race with multiple ArangoDeployments within single namespace
- Allow to define Member Recreation Policy within group
- Replace 'github.com/dgrijalva/jwt-go' with 'github.com/golang-jwt/jwt'
- Update 'github.com/gin-gonic/gin' dependency to v1.7.2

## [1.2.0](https://github.com/arangodb/kube-arangodb/tree/1.2.0) (2021-07-16)
- Enable "Operator Internal Metrics Exporter" by default
- Enable "Operator Maintenance Management Support" by default
- Add Operator `/api/v1/version` endpoint

## [1.1.10](https://github.com/arangodb/kube-arangodb/tree/1.1.10) (2021-07-06)
- Switch K8S CRD API to V1
- Deprecate Alpine image usage
- Use persistent name and namespace in ArangoDeployment reconcilation loop
- Remove finalizers when Server container is already terminated and reduce initial reconciliation delay
- Add new logger services - reconciliation and event

## [1.1.9](https://github.com/arangodb/kube-arangodb/tree/1.1.9) (2021-05-28)
- Add IP, DNS, ShortDNS, HeadlessService (Default) communication methods
- Migrate ArangoExporter into Operator code

## [1.1.8](https://github.com/arangodb/kube-arangodb/tree/1.1.8) (2021-04-21)
- Prevent Single member recreation
- Add OwnerReference to ClusterIP member service
- Add InternalPort to ServerGroupSpec to allow user to expose tcp connection over localhost for sidecars

## [1.1.7](https://github.com/arangodb/kube-arangodb/tree/1.1.7) (2021-04-14)
- Bump Kubernetes Dependencies to 1.19.x
- Add ArangoMember status propagation
- Add ShutdownMethod option for members
- Fix Maintenance Plan actions

## [1.1.6](https://github.com/arangodb/kube-arangodb/tree/1.1.6) (2021-03-02)
- Add ArangoMember Resource and required RBAC rules

## [1.1.5](https://github.com/arangodb/kube-arangodb/tree/1.1.5) (2021-02-20)
- Fix AKS Volume Resize mode
- Use cached status in member client creation
- Remove failed DBServers
- Remove deadlock in internal cache
- Replace CleanOut action with ResignLeadership on rotate PVC resize mode

## [1.1.4](https://github.com/arangodb/kube-arangodb/tree/1.1.4) (2021-02-15)
- Add support for spec.ClusterDomain to be able to use FQDN in ArangoDB cluster communication
- Add Version Check feature with extended Upgrade checks
- Fix Upgrade failures recovery
- Add ResignLeadership action before Upgrade, Restart and Shutdown actions

## [1.1.3](https://github.com/arangodb/kube-arangodb/tree/1.1.3) (2020-12-16)
- Add v2alpha1 API for ArangoDeployment and ArangoDeploymentReplication
- Migrate CRD to apiextensions.k8s.io/v1
- Add customizable log levels per service
- Move Upgrade as InitContainer and fix Direct Image discovery mode
- Allow to remove currently executed plan by annotation

## [1.1.2](https://github.com/arangodb/kube-arangodb/tree/1.1.2) (2020-11-11)
- Fix Bootstrap phase and move it under Plan

## [1.1.1](https://github.com/arangodb/kube-arangodb/tree/1.1.1) (2020-11-04)
- Allow to mount EmptyDir
- Allow to specify initContainers in pods
- Add serviceAccount, resources and securityContext fields to ID Group
- Allow to override Entrypoint
- Add NodeSelector to Deployment Helm Chart

## [1.1.0](https://github.com/arangodb/kube-arangodb/tree/1.1.0) (2020-10-14)
- Change NumberOfCores and MemoryOverride flags to be set to true by default
- Enable by default and promote to Production Ready - JWT Rotation Feature, TLS Rotation Feature
- Deprecate K8S < 1.16
- Fix Upgrade procedure to safely evict pods during upgrade
- Fix Panics in Deployments without authentication
- Fix ChaosMonkey mode
- Allow append on empty annotations
- Add annotations and labels on pod creation

## [1.0.8](https://github.com/arangodb/kube-arangodb/tree/1.0.8) (2020-09-10)
- Fix Volume rotation on AKS

## [1.0.7](https://github.com/arangodb/kube-arangodb/tree/1.0.7) (2020-09-09)
- Always use JWT Authorized requests in internal communication
- Add Operator Maintenance Management feature
- Add support for ARANGODB_OVERRIDE_DETECTED_NUMBER_OF_CORES ArangoDB Environment Variable
- Allow to use privileged pods in ArangoStorage

## [1.0.6](https://github.com/arangodb/kube-arangodb/tree/1.0.6) (2020-08-19)
- Add Operator Namespaced mode (Alpha)
- Fix ActiveFailover Upgrade procedure

## [1.0.5](https://github.com/arangodb/kube-arangodb/tree/1.0.5) (2020-08-05)
- Add Labels and Annotations to ServiceMonitor
- Allow to expose Exporter in HTTP with secured Deployments
- Change rotation by annotation order (coordinator before dbserver)
- Fix NodeAffinity propagation
- Allow to disable Foxx Queues on Cluster mode

## [1.0.4](https://github.com/arangodb/kube-arangodb/tree/1.0.4) (2020-07-28)
- Add Encryption Key rotation feature for ArangoDB EE 3.7+
- Improve TLS CA and Keyfile rotation for CE and EE
- Add runtime TLS rotation for ArangoDB EE 3.7+
- Add Kustomize support
- Improve Helm 3 support
- Allow to customize ID Pod selectors
- Add Label and Envs Pod customization
- Improved JWT Rotation
- Allow to customize Security Context in pods
- Remove dead Coordinators in Cluster mode
- Add AutoRecovery flag to recover cluster in case of deadlock
- Add Operator Single mode
- Improve SecurityContext settings
- Update k8s dependency to 1.15.11
- Add Scope parameter to Operator

## [1.0.3](https://github.com/arangodb/kube-arangodb/tree/1.0.3) (2020-05-25)
- Prevent deletion of not known PVC's
- Move Restore as Plan

## [1.0.2](https://github.com/arangodb/kube-arangodb/tree/1.0.2) (2020-04-16)
- Added additional checks in UpToDate condition
- Added extended Rotation check for Cluster mode
- Removed old rotation logic (rotation of ArangoDeployment may be enforced after Operator upgrade)
- Added UpToDate condition in ArangoDeployment Status

## [1.0.1](https://github.com/arangodb/kube-arangodb/tree/1.0.1) (2020-03-25)
- Added Customizable Affinity settings for ArangoDB Member Pods
- Added possibility to override default images used by ArangoDeployment
- Added possibility to set probes on all groups
- Added Image Discovery type in ArangoDeployment spec
- Prevent Agency Members recreation
- Added Customizable Volumes and VolumeMounts for ArangoDB server container
- Added MemoryOverride flag for ArangoDB >= 3.6.3
- Improved Rotation discovery process
- Added annotation to rotate ArangoDeployment in secure way

## [1.0.0](https://github.com/arangodb/kube-arangodb/tree/1.0.0) (2020-03-03)
- Removal of v1alpha support for ArangoDeployment, ArangoDeploymentReplication, ArangoBackup
- Added new command to operator - version

## [0.4.5](https://github.com/arangodb/kube-arangodb/tree/0.4.5) (2020-03-02)
- Add Customizable SecurityContext for ArangoDeployment pods

## [0.4.4](https://github.com/arangodb/kube-arangodb/tree/0.4.4) (2020-02-27)
- Add new VolumeResize mode to be compatible with Azure flow
- Allow to customize probe configuration options
- Add new upgrade flag for ArangoDB 3.6.0<=

## [0.4.3](https://github.com/arangodb/kube-arangodb/tree/0.4.3) (2020-01-31)
- Prevent DBServer deletion if there are any shards active on it
- Add Maintenance mode annotation for ArangoDeployment

## [0.4.2](https://github.com/arangodb/kube-arangodb/tree/0.4.2) (2019-11-12)
- AntiAffinity for operator pods.
- Add CRD API v1 with support for v1alpha.
- Allow to set annotations in ArangoDeployment resources.
- Add UBI based image.

## [0.4.0](https://github.com/arangodb/kube-arangodb/tree/0.4.0) (2019-10-09)
- Further helm chart fixes for linter.
- Support hot backup.
- Disable scaling buttons if scaling is not possible.

## [0.3.16](https://github.com/arangodb/kube-arangodb/tree/0.3.16) (2019-09-25)
- Revised helm charts.
- Use separate service account for operator.
- Support for ResignLeadership job.
- Allow to set ImagePullSecrets in pods.
- Bug fixes.

## [0.3.15]() (never released, only previews existed)

## [0.3.14](https://github.com/arangodb/kube-arangodb/tree/0.3.14) (2019-08-07)
- Bug fixes for custom sidecars.
- More tests

## [0.3.13](https://github.com/arangodb/kube-arangodb/tree/0.3.13) (2019-08-02)
- Added side car changed to pod rotation criterium
- Added ArangoDB version and image id to member status
- Fix bug with MemberOfCluster condition
- Added test for resource change

## [0.3.12](https://github.com/arangodb/kube-arangodb/tree/0.3.12) (2019-07-04)
- Limit source IP ranges for external services

## [0.3.11](https://github.com/arangodb/kube-arangodb/tree/0.3.11) (2019-06-07)
- Introduced volume claim templates for all server groups that require volume.
- Added arangodb-exporter support as sidecar to all arangodb pods.
- Fixed a bug in the case that all coordinators failed.
- Increase some timeouts in cluster observation.
- Ignore connection errors when removing servers.
- Switch to go 1.12 and modules.
- User sidecars.

## [0.3.10](https://github.com/arangodb/kube-arangodb/tree/0.3.10) (2019-04-04)
- Added Pod Disruption Budgets for all server groups in production mode.
- Added Priority Class Name to be specified per server group.
- Forward resource requirements to k8s.
- Automatic creation of randomized root password on demand.
- Volume resizing (only enlarge).
- Allow to disable liveness probes, increase timeouts in defaults.
- Handle case of all coordinators gone better.
- Added `MY_NODE_NAME` and `NODE_NAME` env vars for all pods.
- Internal communications with ArangoDB more secure through tokens which
  are limited to certain API paths.
- Rolling upgrade waits till all shards are in sync before proceeding to
  next dbserver, even if it takes longer than 15 min.
- Improve installation and upgrade instructions in README.

## [0.3.9](https://github.com/arangodb/kube-arangodb/tree/0.3.9) (2019-02-28)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.3.8...0.3.9)
- Fixed a serious bug in rolling upgrades which was introduced in 0.3.8.
- Document the drain procedure for k8s nodes.
- Wait for shards to be in sync before continuing upgrade process.
- Rotate members when patch-level upgrade.
- Don't trigger cleanout server during upgrade.
- More robust remove-server actions.

## [0.3.8](https://github.com/arangodb/kube-arangodb/tree/0.3.8) (2019-02-19)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.3.7...0.3.8)

- Added scaling limits to spec and enforce in operator.
- npm update for dashboard to alleviate security problems.
- Added bare metal walk through to documentation.
- Wait for coordinator to be ready in kubernetes.
- Schedule only one CleanOutServer job in drain scenario, introduce
  Drain phase.
- Take care of case that server is terminated by drain before cleanout
  has completed.
- Added undocumented force-status-reload status field.
- Take care of case that all coordinators have failed: delete all
  coordinator pods and create new ones.
- Updated lodash for dashboard.
- Try harder to remove server from cluster if it does not work right away.
- Update member status, if once decided to drain, continue draining.
  This takes care of more corner cases.

## [0.3.7](https://github.com/arangodb/kube-arangodb/tree/0.3.7) (2019-01-03)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.3.6...0.3.7)

**Merged pull requests:**

- Use jwt-keyfile option if available. [\#318](https://github.com/arangodb/kube-arangodb/pull/318)
- StorageOperator Volume Size Fix [\#316](https://github.com/arangodb/kube-arangodb/pull/316)

## [0.3.6](https://github.com/arangodb/kube-arangodb/tree/0.3.6) (2018-12-06)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.3.5...0.3.6)

**Closed issues:**

- Dashboards not aware of kube-proxy [\#278](https://github.com/arangodb/kube-arangodb/issues/278)

**Merged pull requests:**

- Link to k8s platform tutorials. [\#313](https://github.com/arangodb/kube-arangodb/pull/313)
- Updated Go-Driver to latest version. [\#312](https://github.com/arangodb/kube-arangodb/pull/312)
- NodeSelector [\#311](https://github.com/arangodb/kube-arangodb/pull/311)
- Docs: Formatting [\#310](https://github.com/arangodb/kube-arangodb/pull/310)
- Doc: remove duplicate chapter [\#309](https://github.com/arangodb/kube-arangodb/pull/309)
- Doc: remove blanks after tripple tics [\#308](https://github.com/arangodb/kube-arangodb/pull/308)
- License Key [\#307](https://github.com/arangodb/kube-arangodb/pull/307)
- Updated packages containing vulnerabilities [\#306](https://github.com/arangodb/kube-arangodb/pull/306)
- Advertised Endpoints [\#299](https://github.com/arangodb/kube-arangodb/pull/299)

## [0.3.5](https://github.com/arangodb/kube-arangodb/tree/0.3.5) (2018-11-20)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.3.4...0.3.5)

**Closed issues:**

- Istio compatibility issue [\#260](https://github.com/arangodb/kube-arangodb/issues/260)

**Merged pull requests:**

- Fixing imageID retrieval issue when sidecars are injected. [\#302](https://github.com/arangodb/kube-arangodb/pull/302)
- Bug fix/fix immutable reset [\#301](https://github.com/arangodb/kube-arangodb/pull/301)
- Fixing small type in readme [\#300](https://github.com/arangodb/kube-arangodb/pull/300)
- Make timeout configurable. [\#298](https://github.com/arangodb/kube-arangodb/pull/298)
- fixed getLoadBalancerIP to also handle hostnames [\#297](https://github.com/arangodb/kube-arangodb/pull/297)

## [0.3.4](https://github.com/arangodb/kube-arangodb/tree/0.3.4) (2018-11-06)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.3.3...0.3.4)

**Merged pull requests:**

- Try to repair changelog generator. [\#296](https://github.com/arangodb/kube-arangodb/pull/296)
- Fixing uninitialised `lastNumberOfServers`. [\#294](https://github.com/arangodb/kube-arangodb/pull/294)
- Fixes for semiautomation. [\#293](https://github.com/arangodb/kube-arangodb/pull/293)
- add ebs volumes to eks doc [\#295](https://github.com/arangodb/kube-arangodb/pull/295)

## [0.3.3](https://github.com/arangodb/kube-arangodb/tree/0.3.3) (2018-11-02)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.3.2...0.3.3)

**Closed issues:**

- `manifests/arango-crd.yaml` not in repository [\#292](https://github.com/arangodb/kube-arangodb/issues/292)

**Merged pull requests:**

- Make semiautomation files self-contained. [\#291](https://github.com/arangodb/kube-arangodb/pull/291)

## [0.3.2](https://github.com/arangodb/kube-arangodb/tree/0.3.2) (2018-11-02)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.3.1...0.3.2)

**Closed issues:**

- Operator redeployed not fully functional [\#273](https://github.com/arangodb/kube-arangodb/issues/273)
- Busy Update Loop on PKS [\#272](https://github.com/arangodb/kube-arangodb/issues/272)
- scaling down in production starts pending pods to terminate them immediately [\#267](https://github.com/arangodb/kube-arangodb/issues/267)
- crd inclusion in helm chart prevents subsequent deployments to alternate namespaces [\#261](https://github.com/arangodb/kube-arangodb/issues/261)
- Tutorials with real world examples [\#229](https://github.com/arangodb/kube-arangodb/issues/229)

**Merged pull requests:**

- UI Fix [\#290](https://github.com/arangodb/kube-arangodb/pull/290)
- Revisited scale up and scale down. [\#288](https://github.com/arangodb/kube-arangodb/pull/288)
- Bug fix/extra crd yaml [\#287](https://github.com/arangodb/kube-arangodb/pull/287)
- Documentation/add aks tutorial [\#286](https://github.com/arangodb/kube-arangodb/pull/286)
- IPv6 revisited [\#285](https://github.com/arangodb/kube-arangodb/pull/285)
- Bug fix/readiness upgrade fix [\#283](https://github.com/arangodb/kube-arangodb/pull/283)
- Revert "Skip LoadBalancer Test" [\#282](https://github.com/arangodb/kube-arangodb/pull/282)
- Updated node modules to fix vulnerabilities [\#281](https://github.com/arangodb/kube-arangodb/pull/281)
- First stab at semiautomation. [\#280](https://github.com/arangodb/kube-arangodb/pull/280)
- When doing tests, always pull the image. [\#279](https://github.com/arangodb/kube-arangodb/pull/279)
- Break PKS Loop [\#277](https://github.com/arangodb/kube-arangodb/pull/277)
- Fixed readiness route. [\#276](https://github.com/arangodb/kube-arangodb/pull/276)
- Bug fix/scale up error [\#275](https://github.com/arangodb/kube-arangodb/pull/275)
- minor fix in template generation [\#274](https://github.com/arangodb/kube-arangodb/pull/274)
- Added `disableIPV6` Spec entry. [\#271](https://github.com/arangodb/kube-arangodb/pull/271)
- Test Image Option [\#270](https://github.com/arangodb/kube-arangodb/pull/270)
- Skip LoadBalancer Test [\#269](https://github.com/arangodb/kube-arangodb/pull/269)
- Test/templates [\#266](https://github.com/arangodb/kube-arangodb/pull/266)
- Updated examples to use version 3.3.17. [\#265](https://github.com/arangodb/kube-arangodb/pull/265)
- Unified Readiness Test [\#264](https://github.com/arangodb/kube-arangodb/pull/264)
- Use correct templateoptions for helm charts [\#258](https://github.com/arangodb/kube-arangodb/pull/258)
- Add advanced dc2dc to acceptance test. [\#252](https://github.com/arangodb/kube-arangodb/pull/252)
- adding EKS tutorial [\#289](https://github.com/arangodb/kube-arangodb/pull/289)

## [0.3.1](https://github.com/arangodb/kube-arangodb/tree/0.3.1) (2018-09-25)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.3.0...0.3.1)

**Closed issues:**

- Helm chart not deploying custom resource definitions [\#254](https://github.com/arangodb/kube-arangodb/issues/254)
- `go get` failing due to nonexistent arangodb/arangosync repo [\#249](https://github.com/arangodb/kube-arangodb/issues/249)
- Helm chart download links broken \(404\) [\#248](https://github.com/arangodb/kube-arangodb/issues/248)
- Make it easy to deploy in another namespace [\#230](https://github.com/arangodb/kube-arangodb/issues/230)
- Deployment Failed to Start in different Namespace other than Default [\#223](https://github.com/arangodb/kube-arangodb/issues/223)

**Merged pull requests:**

- Bugfix/sed on linux [\#259](https://github.com/arangodb/kube-arangodb/pull/259)
- README updates, removing `kubectl apply -f crd.yaml` [\#256](https://github.com/arangodb/kube-arangodb/pull/256)
- Include CRD in helm chart [\#255](https://github.com/arangodb/kube-arangodb/pull/255)

## [0.3.0](https://github.com/arangodb/kube-arangodb/tree/0.3.0) (2018-09-07)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.2.2...0.3.0)

**Closed issues:**

- Provide an option to add SubjectAltName or option to disable SSL [\#239](https://github.com/arangodb/kube-arangodb/issues/239)
- Use go-upgrade-rules [\#234](https://github.com/arangodb/kube-arangodb/issues/234)
- Spot the difference [\#225](https://github.com/arangodb/kube-arangodb/issues/225)
- How to Delete ArangoDeployment [\#224](https://github.com/arangodb/kube-arangodb/issues/224)
- Unable to delete pods, stuck in terminating state [\#220](https://github.com/arangodb/kube-arangodb/issues/220)
- Do not allow "critical" cmdline arguments to be overwritten [\#207](https://github.com/arangodb/kube-arangodb/issues/207)

**Merged pull requests:**

- Avoid use of arangosync packages [\#250](https://github.com/arangodb/kube-arangodb/pull/250)
- Fixed PV creation on kubernetes 1.11 [\#247](https://github.com/arangodb/kube-arangodb/pull/247)
- Resilience improvements [\#246](https://github.com/arangodb/kube-arangodb/pull/246)
- Adding GKE tutorial [\#245](https://github.com/arangodb/kube-arangodb/pull/245)
- Reject critical options during validation fixes \#207 [\#243](https://github.com/arangodb/kube-arangodb/pull/243)
- Trying to stabalize resilience tests [\#242](https://github.com/arangodb/kube-arangodb/pull/242)
- Adding helm charts for deploying the operators [\#238](https://github.com/arangodb/kube-arangodb/pull/238)
- Include license in upgrade check [\#237](https://github.com/arangodb/kube-arangodb/pull/237)
- Use new CurrentImage field to prevent unintended upgrades. [\#236](https://github.com/arangodb/kube-arangodb/pull/236)
- Use go-upgrade-rules to make "is upgrade allowed" decision fixes \#234 [\#235](https://github.com/arangodb/kube-arangodb/pull/235)
- Updated versions to known "proper" versions [\#233](https://github.com/arangodb/kube-arangodb/pull/233)
- Applying defaults after immutable fields have been reset [\#232](https://github.com/arangodb/kube-arangodb/pull/232)
- Updated go-driver to latest version [\#231](https://github.com/arangodb/kube-arangodb/pull/231)
- EE note for Kubernetes DC2DC [\#222](https://github.com/arangodb/kube-arangodb/pull/222)
- Documented dashboard usage [\#219](https://github.com/arangodb/kube-arangodb/pull/219)
- Load balancing tests [\#218](https://github.com/arangodb/kube-arangodb/pull/218)
- Add links to other operators in dashboard menu [\#217](https://github.com/arangodb/kube-arangodb/pull/217)
- Grouping style elements in 1 place [\#216](https://github.com/arangodb/kube-arangodb/pull/216)
- Adding ArangoDeploymentReplication dashboard. [\#215](https://github.com/arangodb/kube-arangodb/pull/215)
- Do not build initcontainer for imageid pod [\#214](https://github.com/arangodb/kube-arangodb/pull/214)
- Dashboard for ArangoLocalStorage operator [\#213](https://github.com/arangodb/kube-arangodb/pull/213)
- Adjust documentation based on new load balancer support. [\#212](https://github.com/arangodb/kube-arangodb/pull/212)
- Feature/dashboard [\#211](https://github.com/arangodb/kube-arangodb/pull/211)
- Use gin as HTTP server framework [\#210](https://github.com/arangodb/kube-arangodb/pull/210)
- Dashboard design concept [\#209](https://github.com/arangodb/kube-arangodb/pull/209)

## [0.2.2](https://github.com/arangodb/kube-arangodb/tree/0.2.2) (2018-06-29)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.2.1...0.2.2)

**Closed issues:**

- Unable to unset standard storage class in GKE using kubectl [\#200](https://github.com/arangodb/kube-arangodb/issues/200)
- Fix operators Deployment spec wrt minimum availability [\#198](https://github.com/arangodb/kube-arangodb/issues/198)
- Rotate server when cmdline arguments change [\#189](https://github.com/arangodb/kube-arangodb/issues/189)

**Merged pull requests:**

- Set a `role=leader` label on the Pod who won the leader election [\#208](https://github.com/arangodb/kube-arangodb/pull/208)
- Rotate server on changed arguments [\#206](https://github.com/arangodb/kube-arangodb/pull/206)
- Documentation fixes [\#205](https://github.com/arangodb/kube-arangodb/pull/205)
- Fixed get/set Default flag for StorageClasses [\#204](https://github.com/arangodb/kube-arangodb/pull/204)
- Log improvements [\#203](https://github.com/arangodb/kube-arangodb/pull/203)
- All operator Pods will now reach the Ready state. [\#201](https://github.com/arangodb/kube-arangodb/pull/201)

## [0.2.1](https://github.com/arangodb/kube-arangodb/tree/0.2.1) (2018-06-19)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.2.0...0.2.1)

## [0.2.0](https://github.com/arangodb/kube-arangodb/tree/0.2.0) (2018-06-19)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.1.0...0.2.0)

**Closed issues:**

- Guard operations that yield downtime with an `downtimeAllowed` field [\#190](https://github.com/arangodb/kube-arangodb/issues/190)
- Require at least 2 dbservers for `Cluster` deployment [\#178](https://github.com/arangodb/kube-arangodb/issues/178)
- Resource re-deployments when changing specific specs [\#164](https://github.com/arangodb/kube-arangodb/issues/164)
- PVC's can get stuck in Terminating state [\#157](https://github.com/arangodb/kube-arangodb/issues/157)
- PVC [\#156](https://github.com/arangodb/kube-arangodb/issues/156)
- Add timeout for reconciliation plan\(items\) [\#154](https://github.com/arangodb/kube-arangodb/issues/154)
- Add setting to specify ServiceAccount for deployment [\#146](https://github.com/arangodb/kube-arangodb/issues/146)
- Finalizers TODO [\#138](https://github.com/arangodb/kube-arangodb/issues/138)
- Prevent deleting pods \(manually\) using finalizers [\#134](https://github.com/arangodb/kube-arangodb/issues/134)
- Set controller of pods to support `kubectl drain` [\#132](https://github.com/arangodb/kube-arangodb/issues/132)
- Add option to taint pods [\#131](https://github.com/arangodb/kube-arangodb/issues/131)
- OpenShift: No DB is getting deployed [\#128](https://github.com/arangodb/kube-arangodb/issues/128)
- ArangoDeploymentTasks [\#34](https://github.com/arangodb/kube-arangodb/issues/34)
- ArangoLocalStorage tasks [\#33](https://github.com/arangodb/kube-arangodb/issues/33)

**Merged pull requests:**

- Adding downtimeAllowed field [\#194](https://github.com/arangodb/kube-arangodb/pull/194)
- Added tutorial for configuring DC2DC of Kubernetes [\#187](https://github.com/arangodb/kube-arangodb/pull/187)
- Various TLS & Sync related fixes [\#186](https://github.com/arangodb/kube-arangodb/pull/186)
- Use standard EventRecord to use event compression [\#185](https://github.com/arangodb/kube-arangodb/pull/185)
- Fixed ID prefix for single servers [\#184](https://github.com/arangodb/kube-arangodb/pull/184)
- Allow changing server group storage class. [\#183](https://github.com/arangodb/kube-arangodb/pull/183)
- Added test timeouts to all stages [\#182](https://github.com/arangodb/kube-arangodb/pull/182)
- Added renewal of deployment TLS CA certificate [\#181](https://github.com/arangodb/kube-arangodb/pull/181)
- Min dbserver count is 2. Revert phase when cleanout has failed [\#180](https://github.com/arangodb/kube-arangodb/pull/180)
- Prefer distinct nodes, even when not required [\#179](https://github.com/arangodb/kube-arangodb/pull/179)
- Added duration test app [\#177](https://github.com/arangodb/kube-arangodb/pull/177)
- Improved readiness probe, database services only use ready pods [\#176](https://github.com/arangodb/kube-arangodb/pull/176)
- Documenting acceptance test [\#175](https://github.com/arangodb/kube-arangodb/pull/175)
- Avoid useless warnings in log [\#174](https://github.com/arangodb/kube-arangodb/pull/174)
- Hide "dangerous" functions of MemberStatusList [\#173](https://github.com/arangodb/kube-arangodb/pull/173)
- Avoid overwriting status changes [\#172](https://github.com/arangodb/kube-arangodb/pull/172)
- Abort reconcilientation plan on failed cleanout server [\#171](https://github.com/arangodb/kube-arangodb/pull/171)
- Improving documentation [\#170](https://github.com/arangodb/kube-arangodb/pull/170)
- Remove service stickyness [\#169](https://github.com/arangodb/kube-arangodb/pull/169)
- Prevent deleting the PV when the PVC has already been attached to it [\#168](https://github.com/arangodb/kube-arangodb/pull/168)
- Various test improvements [\#167](https://github.com/arangodb/kube-arangodb/pull/167)
- Added unit tests for pv\_creator.go [\#166](https://github.com/arangodb/kube-arangodb/pull/166)
- Added finalizer on deployment, used to remove child finalizers on delete [\#165](https://github.com/arangodb/kube-arangodb/pull/165)
- Fix endless rotation because of serviceAccount `default` [\#163](https://github.com/arangodb/kube-arangodb/pull/163)
- Force volumes to unique nodes for production environments [\#162](https://github.com/arangodb/kube-arangodb/pull/162)
- Improved Service documentation [\#161](https://github.com/arangodb/kube-arangodb/pull/161)
- Reconciliation plan-item timeout [\#160](https://github.com/arangodb/kube-arangodb/pull/160)
- Operator high-availability [\#155](https://github.com/arangodb/kube-arangodb/pull/155)
- Cleanup long terminating stateful pods [\#153](https://github.com/arangodb/kube-arangodb/pull/153)
- Allow customization of serviceAccountName for pods [\#152](https://github.com/arangodb/kube-arangodb/pull/152)
- Cleanup stateless pods that are in terminating state for a long time [\#151](https://github.com/arangodb/kube-arangodb/pull/151)
- Added no-execute tolerations on operators to failover quicker [\#150](https://github.com/arangodb/kube-arangodb/pull/150)
- Replication shard status in ArangoDeploymentReplication status [\#148](https://github.com/arangodb/kube-arangodb/pull/148)
- Sync access packages [\#147](https://github.com/arangodb/kube-arangodb/pull/147)
- Adding syncmaster&worker reconciliation support. [\#145](https://github.com/arangodb/kube-arangodb/pull/145)
- Fixes needed to run on latest openshift. [\#144](https://github.com/arangodb/kube-arangodb/pull/144)
- `ArangoDeploymentReplication` resource [\#143](https://github.com/arangodb/kube-arangodb/pull/143)
- Adding deployment replication spec [\#142](https://github.com/arangodb/kube-arangodb/pull/142)
- No stickyness for EA service of type LoadBalancer [\#141](https://github.com/arangodb/kube-arangodb/pull/141)
- Added `tolerations` field to configure tolerations of generated pods. [\#140](https://github.com/arangodb/kube-arangodb/pull/140)
- Inspect node schedulable state [\#139](https://github.com/arangodb/kube-arangodb/pull/139)
- Make use of GOCACHE as docker volume for improved build times [\#137](https://github.com/arangodb/kube-arangodb/pull/137)
- Feature: finalizers [\#136](https://github.com/arangodb/kube-arangodb/pull/136)
- Added a spec regarding the rules for eviction & replacement of pods [\#133](https://github.com/arangodb/kube-arangodb/pull/133)
- Added support for running arangosync master & worker servers. [\#130](https://github.com/arangodb/kube-arangodb/pull/130)
- Updated go-certificates & go-driver to latest versions [\#127](https://github.com/arangodb/kube-arangodb/pull/127)
- Added Database external access service feature [\#126](https://github.com/arangodb/kube-arangodb/pull/126)
- Updated to latest go-driver [\#125](https://github.com/arangodb/kube-arangodb/pull/125)
- BREAKING CHANGE: Deployment mode ResilientSingle renamed to ActiveFailover [\#124](https://github.com/arangodb/kube-arangodb/pull/124)
- add persistent-volume tests [\#97](https://github.com/arangodb/kube-arangodb/pull/97)

## [0.1.0](https://github.com/arangodb/kube-arangodb/tree/0.1.0) (2018-04-06)
[Full Changelog](https://github.com/arangodb/kube-arangodb/compare/0.0.1...0.1.0)

**Closed issues:**

- make sure scripts terminate to avoid hanging CI [\#63](https://github.com/arangodb/kube-arangodb/issues/63)
- prefix environment variables [\#62](https://github.com/arangodb/kube-arangodb/issues/62)
- warning when passing string literal "None" as spec.tls.caSecretName [\#60](https://github.com/arangodb/kube-arangodb/issues/60)

**Merged pull requests:**

- Fixed down/upgrading resilient single deployments. [\#123](https://github.com/arangodb/kube-arangodb/pull/123)
- Various docs improvements & fixes [\#122](https://github.com/arangodb/kube-arangodb/pull/122)
- Added tests for query cursors on various deployments. [\#121](https://github.com/arangodb/kube-arangodb/pull/121)
- Remove upgrade resilient single 3.2 -\> 3.3 test. [\#120](https://github.com/arangodb/kube-arangodb/pull/120)
- Various renamings in tests such that common names are used. [\#119](https://github.com/arangodb/kube-arangodb/pull/119)
- Added envvar \(CLEANUPDEPLOYMENTS\) to cleanup failed tests. [\#118](https://github.com/arangodb/kube-arangodb/pull/118)
- Added test that removes PV, PVC & Pod or dbserver. \[ci VERBOSE=1\] \[ci LONG=1\] \[ci TESTOPTIONS="-test.run ^TestResiliencePVDBServer$"\] [\#117](https://github.com/arangodb/kube-arangodb/pull/117)
- Fixed expected value for ENGINE file in init container of dbserver. [\#116](https://github.com/arangodb/kube-arangodb/pull/116)
- Improved liveness detection [\#115](https://github.com/arangodb/kube-arangodb/pull/115)
- Run chaos-monkey in go-routine to avoid blocking the operator [\#114](https://github.com/arangodb/kube-arangodb/pull/114)
- Added examples for exposing metrics to Prometheus [\#113](https://github.com/arangodb/kube-arangodb/pull/113)
- Replace HTTP server with HTTPS server [\#112](https://github.com/arangodb/kube-arangodb/pull/112)
- Disabled colorizing logs [\#111](https://github.com/arangodb/kube-arangodb/pull/111)
- Safe resource watcher [\#110](https://github.com/arangodb/kube-arangodb/pull/110)
- Archive log files [\#109](https://github.com/arangodb/kube-arangodb/pull/109)
- Doc - Follow file name conventions of main docs, move to Tutorials [\#108](https://github.com/arangodb/kube-arangodb/pull/108)
- Quickly fail when deployment no longer exists [\#107](https://github.com/arangodb/kube-arangodb/pull/107)
- BREAKING CHANGE: Renamed all enum values to title case [\#104](https://github.com/arangodb/kube-arangodb/pull/104)
- Changed TLSSpec.TTL to new string based `Duration` type [\#103](https://github.com/arangodb/kube-arangodb/pull/103)
- Added automatic renewal of TLS server certificates [\#102](https://github.com/arangodb/kube-arangodb/pull/102)
- Adding GettingStarted page and structuring docs for website [\#101](https://github.com/arangodb/kube-arangodb/pull/101)
- Added LivenessProbe & Readiness probe [\#100](https://github.com/arangodb/kube-arangodb/pull/100)
- Patch latest version number in README [\#99](https://github.com/arangodb/kube-arangodb/pull/99)
- Adding CHANGELOG.md generation [\#98](https://github.com/arangodb/kube-arangodb/pull/98)
- Adding chaos-monkey for deployments [\#96](https://github.com/arangodb/kube-arangodb/pull/96)
- Check contents of persisted volume when dbserver is restarting [\#95](https://github.com/arangodb/kube-arangodb/pull/95)
- Added helper to prepull arangodb \(enterprise\) image. This allows the normal tests to have decent timeouts while prevent a timeout caused by a long during image pull. [\#94](https://github.com/arangodb/kube-arangodb/pull/94)
- Fixing PV cleanup [\#93](https://github.com/arangodb/kube-arangodb/pull/93)
- Check member failure [\#92](https://github.com/arangodb/kube-arangodb/pull/92)
- Tracking recent pod terminations [\#91](https://github.com/arangodb/kube-arangodb/pull/91)
- Enable LONG on kube-arangodb-long test [\#90](https://github.com/arangodb/kube-arangodb/pull/90)
- Tests/multi deployment [\#89](https://github.com/arangodb/kube-arangodb/pull/89)
- Tests/modes [\#88](https://github.com/arangodb/kube-arangodb/pull/88)
- increase timeout for long running tests [\#87](https://github.com/arangodb/kube-arangodb/pull/87)
- fix rocksdb\_encryption\_test [\#86](https://github.com/arangodb/kube-arangodb/pull/86)
- fix - /api/version will answer on all servers \(not leader only\) [\#85](https://github.com/arangodb/kube-arangodb/pull/85)
- fixes required after merge [\#84](https://github.com/arangodb/kube-arangodb/pull/84)
- Deployment state -\> phase [\#83](https://github.com/arangodb/kube-arangodb/pull/83)
- Added detection on unschedulable pods [\#82](https://github.com/arangodb/kube-arangodb/pull/82)
- AsOwner no longer things the owner refers to a controller. It refers to the ArangoDeployment [\#81](https://github.com/arangodb/kube-arangodb/pull/81)
- Store & compare hash of secrets. [\#80](https://github.com/arangodb/kube-arangodb/pull/80)
- Control jenkins from git commit log. [\#79](https://github.com/arangodb/kube-arangodb/pull/79)
- Fix scale-up [\#78](https://github.com/arangodb/kube-arangodb/pull/78)
- Added terminated-pod cleanup to speed up re-creation of pods. [\#77](https://github.com/arangodb/kube-arangodb/pull/77)
- add upgrade tests [\#76](https://github.com/arangodb/kube-arangodb/pull/76)
- check result of api version call [\#75](https://github.com/arangodb/kube-arangodb/pull/75)
- Also watch changes in PVCs and Services [\#74](https://github.com/arangodb/kube-arangodb/pull/74)
- Feature/test individual pod deletion [\#72](https://github.com/arangodb/kube-arangodb/pull/72)
- Moved low level resource \(pod,pvc,secret,service\) creation & inspection to resources sub-package. [\#71](https://github.com/arangodb/kube-arangodb/pull/71)
- Moved reconciliation code to separate package [\#70](https://github.com/arangodb/kube-arangodb/pull/70)
- Test/different deployments resilient [\#69](https://github.com/arangodb/kube-arangodb/pull/69)
- Store accepted spec [\#68](https://github.com/arangodb/kube-arangodb/pull/68)
- Fixed behavior for scaling UI integration wrt startup of the cluster [\#67](https://github.com/arangodb/kube-arangodb/pull/67)
- Fixed immitable `mode` field. [\#66](https://github.com/arangodb/kube-arangodb/pull/66)
- Integrate with scaling web-UI [\#65](https://github.com/arangodb/kube-arangodb/pull/65)
- add test for different deployments [\#64](https://github.com/arangodb/kube-arangodb/pull/64)
- Fixed validation of tls.caSecretName=None [\#61](https://github.com/arangodb/kube-arangodb/pull/61)
- Feature/add tests for immutable cluster parameters [\#59](https://github.com/arangodb/kube-arangodb/pull/59)
- rename test function [\#58](https://github.com/arangodb/kube-arangodb/pull/58)
- Detecting ImageID & ArangoDB version. [\#57](https://github.com/arangodb/kube-arangodb/pull/57)
- Adds ssl support for scaling test [\#53](https://github.com/arangodb/kube-arangodb/pull/53)
- Rotation support for members. [\#49](https://github.com/arangodb/kube-arangodb/pull/49)
- begin to add tests for `apis/storage/v1alpha` [\#36](https://github.com/arangodb/kube-arangodb/pull/36)

## [0.0.1](https://github.com/arangodb/kube-arangodb/tree/0.0.1) (2018-03-20)
**Merged pull requests:**

- Changed scope of ArangoLocalStorage to Cluster. [\#56](https://github.com/arangodb/kube-arangodb/pull/56)
- External crd creation [\#55](https://github.com/arangodb/kube-arangodb/pull/55)
- Rename default docker image to kube-arangodb [\#54](https://github.com/arangodb/kube-arangodb/pull/54)
- Splitting operator in two parts [\#52](https://github.com/arangodb/kube-arangodb/pull/52)
- Turn on TLS by default [\#51](https://github.com/arangodb/kube-arangodb/pull/51)
- Rename repository to `kube-arangodb` [\#48](https://github.com/arangodb/kube-arangodb/pull/48)
- Use single image tag to prevent polluting the docker hub [\#47](https://github.com/arangodb/kube-arangodb/pull/47)
- Renamed pkg/apis/arangodb to pkg/apis/deployment [\#46](https://github.com/arangodb/kube-arangodb/pull/46)
- Added release code [\#45](https://github.com/arangodb/kube-arangodb/pull/45)
- Cleaning up deployment, avoiding docker overrides [\#44](https://github.com/arangodb/kube-arangodb/pull/44)
- TLS support [\#43](https://github.com/arangodb/kube-arangodb/pull/43)
- Adds "Storage Resource" to user README [\#42](https://github.com/arangodb/kube-arangodb/pull/42)
- Reworked TLS spec [\#41](https://github.com/arangodb/kube-arangodb/pull/41)
- Set sesion affinity for coordinator [\#40](https://github.com/arangodb/kube-arangodb/pull/40)
- Set PublishNotReadyAddresses on coordinator&syncmasters service [\#39](https://github.com/arangodb/kube-arangodb/pull/39)
- Prepare test cluster [\#38](https://github.com/arangodb/kube-arangodb/pull/38)
- Run tests on multiple clusters in parallel [\#37](https://github.com/arangodb/kube-arangodb/pull/37)
- Implemented isDefault behavior of storage class [\#35](https://github.com/arangodb/kube-arangodb/pull/35)
- add some tests for util/k8sutil/erros.go [\#32](https://github.com/arangodb/kube-arangodb/pull/32)
- Adding `ArangoLocalStorage` resource \(wip\) [\#31](https://github.com/arangodb/kube-arangodb/pull/31)
- Added custom resource spec for ArangoDB Storage operator. [\#30](https://github.com/arangodb/kube-arangodb/pull/30)
- Added unit tests for k8s secrets & utility methods [\#28](https://github.com/arangodb/kube-arangodb/pull/28)
- Added unit test for creating affinity [\#27](https://github.com/arangodb/kube-arangodb/pull/27)
- More simple tests [\#26](https://github.com/arangodb/kube-arangodb/pull/26)
- Changed default storage engine to RocksDB [\#24](https://github.com/arangodb/kube-arangodb/pull/24)
- Adding command line tests for arangod commandlines. [\#23](https://github.com/arangodb/kube-arangodb/pull/23)
- UnitTests for plan\_builder [\#22](https://github.com/arangodb/kube-arangodb/pull/22)
- Unit tests for apis/arangodb/v1alpha package [\#21](https://github.com/arangodb/kube-arangodb/pull/21)
- Fix bash error [\#20](https://github.com/arangodb/kube-arangodb/pull/20)
- Renamed Controller to Operator [\#19](https://github.com/arangodb/kube-arangodb/pull/19)
- Cleanup kubernetes after tests [\#18](https://github.com/arangodb/kube-arangodb/pull/18)
- Adding rocksdb encryption key support [\#17](https://github.com/arangodb/kube-arangodb/pull/17)
- Adding test design [\#16](https://github.com/arangodb/kube-arangodb/pull/16)
- avoid sub-shell creation [\#15](https://github.com/arangodb/kube-arangodb/pull/15)
- Adding authentication support [\#14](https://github.com/arangodb/kube-arangodb/pull/14)
- Scaling deployments [\#13](https://github.com/arangodb/kube-arangodb/pull/13)
- Test framework [\#11](https://github.com/arangodb/kube-arangodb/pull/11)
- Change docs to "authentication default on" [\#10](https://github.com/arangodb/kube-arangodb/pull/10)
- Pod monitoring [\#9](https://github.com/arangodb/kube-arangodb/pull/9)
- Pod affinity [\#8](https://github.com/arangodb/kube-arangodb/pull/8)
- Extended storage docs wrt local storage [\#7](https://github.com/arangodb/kube-arangodb/pull/7)
- Adding event support [\#6](https://github.com/arangodb/kube-arangodb/pull/6)
- Added pod probes [\#5](https://github.com/arangodb/kube-arangodb/pull/5)
- Creating pods [\#4](https://github.com/arangodb/kube-arangodb/pull/4)
- Extending spec & status object. Implementing service & pvc creation [\#3](https://github.com/arangodb/kube-arangodb/pull/3)
- Initial API objects & vendoring [\#2](https://github.com/arangodb/kube-arangodb/pull/2)
- Added specification of custom resource [\#1](https://github.com/arangodb/kube-arangodb/pull/1)



\* *This Change Log was automatically generated by [github_changelog_generator](https://github.com/skywinder/Github-Changelog-Generator)*
