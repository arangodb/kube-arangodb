{{/*
API version of the ArangoPlatformStorage: v1 when the cluster serves it, v1beta1 (deprecated) on older operators
*/}}
{{- define "arango-deployment.platformStorageAPIVersion" -}}
{{- if .Capabilities.APIVersions.Has "platform.arangodb.com/v1/ArangoPlatformStorage" -}}
platform.arangodb.com/v1
{{- else -}}
platform.arangodb.com/v1beta1
{{- end -}}
{{- end -}}
