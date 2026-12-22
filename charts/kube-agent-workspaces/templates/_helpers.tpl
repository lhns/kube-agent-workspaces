{{- define "kaw.name" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end }}

{{- define "kaw.selector" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "kaw.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "kaw.selector" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "kaw.gateway.name" -}}
{{- printf "%s-gateway" (include "kaw.name" . | trunc 55 | trimSuffix "-") -}}
{{- end }}

{{- /* Not the controller's labels: its Deployment would select these pods. */ -}}
{{- define "kaw.gateway.selector" -}}
app.kubernetes.io/name: {{ .Chart.Name }}-gateway
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "kaw.gateway.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "kaw.gateway.selector" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "kaw.litellm.name" -}}
{{- printf "%s-litellm" (include "kaw.name" . | trunc 55 | trimSuffix "-") -}}
{{- end }}

{{- define "kaw.litellm.selector" -}}
app.kubernetes.io/name: {{ .Chart.Name }}-litellm
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "kaw.litellm.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "kaw.litellm.selector" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "kaw.litellm.db.name" -}}
{{- printf "%s-litellm-db" (include "kaw.name" . | trunc 52 | trimSuffix "-") -}}
{{- end }}

{{- define "kaw.litellm.db.selector" -}}
app.kubernetes.io/name: {{ .Chart.Name }}-litellm-db
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "kaw.litellm.db.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "kaw.litellm.db.selector" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}
