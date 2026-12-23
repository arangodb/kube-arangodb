{{/* vim: set filetype=mustache: */}}

{{/*
Expand the name of the chart.
*/}}
{{- define "platform-storage.name" -}}
{{- printf "%s" .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Expand the name of the release.
*/}}
{{- define "platform-storage.releaseName" -}}
{{- printf "%s" .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
API version of the ArangoPlatformStorage: v1 when the cluster serves it, v1beta1 (deprecated) on older operators
*/}}
{{- define "platform-storage.storageAPIVersion" -}}
{{- if .Capabilities.APIVersions.Has "platform.arangodb.com/v1/ArangoPlatformStorage" -}}
platform.arangodb.com/v1
{{- else -}}
platform.arangodb.com/v1beta1
{{- end -}}
{{- end -}}
