{{/*
Copyright 2026 The ThunderID Authors
SPDX-License-Identifier: Apache-2.0
*/}}
{{- define "thunderid-quickstart.name" -}}
{{- default "thunderid" .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "thunderid-quickstart.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s" .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "thunderid-quickstart.labels" -}}
app.kubernetes.io/name: {{ include "thunderid-quickstart.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version | replace "+" "_" }}
{{- end -}}

{{- define "thunderid-quickstart.selectorLabels" -}}
app.kubernetes.io/name: {{ include "thunderid-quickstart.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "thunderid-quickstart.image" -}}
{{- if not (regexMatch "^sha256:[a-fA-F0-9]{64}$" .Values.image.digest) -}}
{{- fail "image.digest must be sha256:<64 hex chars> for the immutable combined Quickstart image" -}}
{{- end -}}
{{- printf "%s@%s" .Values.image.repository .Values.image.digest -}}
{{- end -}}

{{- define "thunderid-quickstart.dpDatabaseClaim" -}}
{{- if .Values.planes.dp.database.existingClaim -}}
{{- .Values.planes.dp.database.existingClaim -}}
{{- else -}}
{{- printf "%s-dp-database" (include "thunderid-quickstart.fullname" .) -}}
{{- end -}}
{{- end -}}

{{- define "thunderid-quickstart.cpDatabaseClaim" -}}
{{- if .Values.planes.cp.database.existingClaim -}}
{{- .Values.planes.cp.database.existingClaim -}}
{{- else -}}
{{- printf "%s-cp-database" (include "thunderid-quickstart.fullname" .) -}}
{{- end -}}
{{- end -}}

{{- define "thunderid-quickstart.dpCertsClaim" -}}
{{- if .Values.planes.dp.certs.existingClaim -}}
{{- .Values.planes.dp.certs.existingClaim -}}
{{- else -}}
{{- printf "%s-dp-certs" (include "thunderid-quickstart.fullname" .) -}}
{{- end -}}
{{- end -}}

{{- define "thunderid-quickstart.cpCertsClaim" -}}
{{- if .Values.planes.cp.certs.existingClaim -}}
{{- .Values.planes.cp.certs.existingClaim -}}
{{- else -}}
{{- printf "%s-cp-certs" (include "thunderid-quickstart.fullname" .) -}}
{{- end -}}
{{- end -}}

{{- define "thunderid-quickstart.dpSecretsClaim" -}}
{{- if .Values.planes.dp.secrets.existingClaim -}}
{{- .Values.planes.dp.secrets.existingClaim -}}
{{- else -}}
{{- printf "%s-dp-secrets" (include "thunderid-quickstart.fullname" .) -}}
{{- end -}}
{{- end -}}
