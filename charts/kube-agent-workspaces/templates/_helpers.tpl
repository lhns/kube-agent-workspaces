{{- define "kaw.name" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end }}

{{- /* Selector and labels take (list . suffix): "" for the controller, else "-gateway" and so on. */ -}}
{{- define "kaw.selector" -}}
{{- $root := index . 0 -}}
app.kubernetes.io/name: {{ $root.Chart.Name }}{{ index . 1 }}
app.kubernetes.io/instance: {{ $root.Release.Name }}
{{- end }}

{{- define "kaw.labels" -}}
{{- $root := index . 0 -}}
helm.sh/chart: {{ printf "%s-%s" $root.Chart.Name $root.Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "kaw.selector" . }}
app.kubernetes.io/version: {{ $root.Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ $root.Release.Service }}
{{- end }}

{{- /* Where the pods may run: the same for all of the chart's Deployments. */ -}}
{{- define "kaw.placement" -}}
{{- with .Values.nodeSelector }}
nodeSelector:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.tolerations }}
tolerations:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.affinity }}
affinity:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{- define "kaw.gateway.name" -}}
{{- printf "%s-gateway" (include "kaw.name" . | trunc 55 | trimSuffix "-") -}}
{{- end }}

{{- /* The Service of the controller's intake of accounts' secrets. */}}
{{- define "kaw.intake.name" -}}
{{- printf "%s-intake" (include "kaw.name" . | trunc 56 | trimSuffix "-") -}}
{{- end }}

{{- /* "true" if accounts are on, which need LiteLLM; else "". */}}
{{- define "kaw.accounts" -}}
{{- if .Values.accounts.enabled -}}
{{- if not .Values.litellm.enabled -}}
{{- fail "accounts.enabled needs litellm.enabled" -}}
{{- end -}}
true
{{- end -}}
{{- end }}

{{- /* The Secret that holds accountsToken. */}}
{{- define "kaw.accounts.secret" -}}
{{- .Values.accounts.existingSecret | default .Values.litellm.existingSecret -}}
{{- end }}

{{- define "kaw.signin.name" -}}
{{- printf "%s-sign-in" (include "kaw.name" . | trunc 55 | trimSuffix "-") -}}
{{- end }}

{{- /* "true" with accounts and an image for the sign-in service; else "". */}}
{{- define "kaw.signin" -}}
{{- if and (include "kaw.accounts" .) .Values.accounts.signIn.image -}}
true
{{- end -}}
{{- end }}

{{- /* The second interface's web app. */}}
{{- define "kaw.secondui.name" -}}
{{- printf "%s-second-ui" (include "kaw.name" . | trunc 53 | trimSuffix "-") -}}
{{- end }}

{{- define "kaw.litellm.name" -}}
{{- printf "%s-litellm" (include "kaw.name" . | trunc 55 | trimSuffix "-") -}}
{{- end }}

{{- define "kaw.litellm.db.name" -}}
{{- printf "%s-litellm-db" (include "kaw.name" . | trunc 52 | trimSuffix "-") -}}
{{- end }}
