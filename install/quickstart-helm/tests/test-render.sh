#!/usr/bin/env bash
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

sed \
  -e 's#sha256:<approved-combined-quickstart-image-digest>#sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa#' \
  -e 's#<64-character-sha256-hex-of-the-same-secret>#aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa#' \
  -e 's#https://<new-cp-management-origin>#https://admin.example.test#' \
  "$ROOT/values-production-example.yaml" > "$TMP/values.yaml"

python3 "$ROOT/test-production-gateway-key.py"
helm lint "$ROOT" -f "$TMP/values.yaml"
helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" > "$TMP/rendered.yaml"
helm template thunder "$ROOT" --namespace thunder --is-upgrade -f "$TMP/values.yaml" > "$TMP/rendered-upgrade.yaml"
grep -q "helm.sh/hook: pre-install,pre-upgrade" "$TMP/rendered-upgrade.yaml"

grep -q 'name: thunder-deployment' "$TMP/rendered.yaml"
grep -q 'name: thunder-service' "$TMP/rendered.yaml"
grep -q 'name: thunder-cp-service' "$TMP/rendered.yaml"
if grep -q 'name: thunder-pln87-private-tls' "$TMP/rendered.yaml"; then
  echo "the existing PLN-87 Service must remain externally managed" >&2
  exit 1
fi
grep -q 'containerPort: 8443' "$TMP/rendered.yaml"
grep -q 'name: pln87-private-tls-config' "$TMP/rendered.yaml"
grep -q 'name: pln87-private-tls-server' "$TMP/rendered.yaml"
grep -q 'name: pln87-private-tls-client-ca' "$TMP/rendered.yaml"
grep -q 'openchoreo-control-application' "$TMP/rendered.yaml"
grep -q 'backstage-oidc-application' "$TMP/rendered.yaml"
grep -q 'dp-applications-dir' "$TMP/rendered.yaml"
grep -q '/opt/thunderid-quickstart/dp/config/resources/applications/openchoreo-control.yaml' "$TMP/rendered.yaml"
grep -q '/opt/thunderid-quickstart/dp/config/resources/applications/backstage-oidc.yaml' "$TMP/rendered.yaml"
grep -q 'QUICKSTART_SETUP_MARKER' "$TMP/rendered.yaml"
grep -A1 'name: QUICKSTART_MIGRATED_BOOTSTRAP' "$TMP/rendered.yaml" | grep -q 'value: "true"'
helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" --set persistence.requirePrepopulated=false > "$TMP/fresh.yaml"
grep -A1 'name: QUICKSTART_MIGRATED_BOOTSTRAP' "$TMP/fresh.yaml" | grep -q 'value: "false"'
grep -q 'management_api_key_hash' "$TMP/rendered.yaml"
grep -q 'audience: "https://admin.example.test/mcp"' "$TMP/rendered.yaml"
grep -q 'DP database claim is empty but persistence.requirePrepopulated=true' "$TMP/rendered.yaml"
grep -q 'CP database claim is empty but persistence.requirePrepopulated=true' "$TMP/rendered.yaml"

if helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" --set replicaCount=2 > /dev/null 2>&1; then
  echo "replicaCount=2 must fail for the SQLite Quickstart pair" >&2
  exit 1
fi

# Preserve the existing issuer-managed delegation policy, now on the DP only.
cat > "$TMP/delegation.yaml" <<'YAML'
configuration:
  oauth:
    delegatedApplications:
      - enabled: true
        generation: fixture-business-v1
        application_id: fixture-business-app
        client_id: fixture-business-client
        subject_id: fixture-user
        organization_unit_id: fixture-ou
        resource_server_id: fixture-rs
        resource_identifier: https://example.test/mcp
        permissions: [github-mcp-read, plane-mcp-read, grafana-mcp-read, kubernetes-mcp-read]
      - enabled: true
        generation: fixture-personal-v1
        application_id: fixture-personal-app
        client_id: fixture-personal-client
        subject_id: fixture-user
        organization_unit_id: fixture-ou
        resource_server_id: fixture-rs
        resource_identifier: https://example.test/mcp
        permissions: [github-mcp-read, plane-mcp-read, grafana-mcp-read, kubernetes-mcp-read]
YAML

helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" --show-only templates/configmap.yaml > "$TMP/default-config.yaml"
helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" -f "$TMP/delegation.yaml" --show-only templates/configmap.yaml > "$TMP/delegated-config.yaml"
helm template thunder "$ROOT" --namespace thunder --is-upgrade -f "$TMP/values.yaml" -f "$TMP/delegation.yaml" --show-only templates/configmap.yaml > "$TMP/upgrade-delegated-config.yaml"
ruby -ryaml -e '
  config = ->(path) {
    data = YAML.safe_load(File.read(path)).fetch("data")
    %w[dp-deployment.yaml cp-deployment.yaml].map { |name| YAML.safe_load(data.fetch(name)) }
  }
  default_dp, default_cp = config.call(ARGV[0])
  expected = YAML.safe_load(File.read(ARGV[3])).fetch("configuration").fetch("oauth").fetch("delegatedApplications")
  abort "default must not render a delegation policy" if default_dp.fetch("oauth", {}).key?("delegated_applications")
  ARGV[1, 2].each do |path|
    dp, cp = config.call(path)
    abort "CP must remain unchanged" unless cp == default_cp
    abort "DP delegation must exactly preserve both entries" unless dp.delete("oauth") == {"delegated_applications" => expected}
    abort "unrelated DP config changed" unless dp == default_dp
  end
  puts "Default unchanged; both exact delegation entries preserved on DP for install and upgrade."
' "$TMP/default-config.yaml" "$TMP/delegated-config.yaml" "$TMP/upgrade-delegated-config.yaml" "$TMP/delegation.yaml"


# Preserve a legacy Service port name/HTTP contract through an explicitly
# configured, separately qualified same-Pod adapter. Native CP remains HTTPS.
cat > "$TMP/legacy-adapter.yaml" <<'YAML'
planes:
  dp:
    service:
      portName: servlet-https
      targetPort: dp-legacy-http
extraContainers:
  - name: fixture-adapter
    image: example.invalid/fixture
    ports:
      - name: dp-legacy-http
        containerPort: 18090
        protocol: TCP
YAML
helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" -f "$TMP/legacy-adapter.yaml" --show-only templates/services.yaml > "$TMP/legacy-services.yaml"
ruby -ryaml -e '
  services = YAML.load_stream(File.read(ARGV[0]))
  dp = services.find { |x| x.fetch("metadata").fetch("name") == "thunder-service" }.fetch("spec").fetch("ports").first
  cp = services.find { |x| x.fetch("metadata").fetch("name") == "thunder-cp-service" }.fetch("spec").fetch("ports").first
  abort "legacy DP Service contract not preserved" unless dp == {"name"=>"servlet-https", "port"=>8090, "targetPort"=>"dp-legacy-http", "protocol"=>"TCP"}
  abort "CP Service changed" unless cp == {"name"=>"cp-https", "port"=>8095, "targetPort"=>"cp-https", "protocol"=>"TCP"}
' "$TMP/legacy-services.yaml"
if helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" --set planes.dp.service.targetPort=unknown-port > /dev/null 2>&1; then
  echo "unknown DP adapter port must fail closed" >&2
  exit 1
fi
grep -q 'targetPort: "dp-https"' "$TMP/rendered.yaml"

echo "Quickstart Helm render assertions passed."
