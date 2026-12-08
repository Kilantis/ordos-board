{{- define "ordos-board.labels" -}}
app.kubernetes.io/name: ordos-board
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | quote }}
{{- end -}}
{{- define "ordos-board.selector" -}}
app.kubernetes.io/name: ordos-board
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
