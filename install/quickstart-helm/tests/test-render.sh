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

# Exercise the rendered init command against the actual Quickstart packaging rules.
mkdir -p "$TMP/cp/apps/console" "$TMP/cp/config/resources/server_configs" "$TMP/out"
cp_dir="$TMP/cp"
cp "$ROOT/../../frontend/apps/console/public/config.js" "$cp_dir/apps/console/config.js"
cp "$ROOT/../../backend/cmd/server/config/resources/server_configs/csp.yaml" \
   "$cp_dir/config/resources/server_configs/csp.yaml"
# Only the two browser assets from build.sh, without a full image build.
sed -n '/^    # The CP Console has no login/,/^    # allow_private_addresses lets/p' \
  "$ROOT/../../build.sh" > "$TMP/package-console.sh"
cp_dir="$cp_dir" CONSOLE_APP_DIST_DIR=apps/console QUICKSTART_DP_PORT=8090 bash -eu "$TMP/package-console.sh"

for manifest in rendered rendered-upgrade; do
  ruby -ryaml -e '
    docs = YAML.load_stream(File.read(ARGV[0]))
    pod = docs.find { |x| x["kind"] == "Deployment" }.dig("spec","template","spec")
    app = pod.fetch("containers").first
    init = pod.fetch("initContainers").find { |x| x["name"] == "render-console-origin" }
    abort unless init["image"] == app["image"] && init["command"] == ["/bin/sh", "-ec"]
    abort unless init.fetch("env") == [{"name"=>"DP_ORIGIN","value"=>"https://auth.rnow.online"}]
    mounts = app.fetch("volumeMounts").select { |m| m["name"] == "console-config" }
    abort unless mounts.map { |m| m["subPath"] }.sort == %w[config.js csp.yaml]
    abort unless mounts.all? { |m| m["readOnly"] && m["mountPath"].end_with?("/" + m["subPath"]) }
    puts init.fetch("args").first
  ' "$TMP/$manifest.yaml" > "$TMP/init.sh"
  grep -q 'jwks_url: "https://localhost:8090/oauth2/jwks"' "$TMP/$manifest.yaml"
  grep -A1 'name: CP_CONSOLE_URL' "$TMP/$manifest.yaml" | grep -q '"https://admin.example.test/console"'
done

sed -e "s|/opt/thunderid-quickstart/cp|\"$cp_dir\"|" -e "s|/rendered/|$TMP/out/|g" \
  "$TMP/init.sh" > "$TMP/local.sh"
for origin in https://auth.rnow.online https://issuer.example.test:9443; do
  DP_ORIGIN="$origin" /bin/sh -ec "$(cat "$TMP/local.sh")"
  test "$(grep -Fc "public_url: \"$origin\"," "$TMP/out/config.js")" = 2
  grep -q 'client_id: "CP_CONSOLE"' "$TMP/out/config.js"
  node - "$TMP/out/config.js" "$origin" <<'JS'
const assert = require('node:assert/strict');
const window = {};
require('node:vm').runInNewContext(require('node:fs').readFileSync(process.argv[2], 'utf8'), {window});
const config = window.__THUNDERID_RUNTIME_CONFIG__;
const expected = new URL(process.argv[3]);
for (const key of ['trusted_issuer', 'gate_client']) {
  assert.equal(config[key].public_url, expected.origin);
  assert.equal(config[key].hostname, expected.hostname);
  assert.equal(config[key].port, Number(expected.port || 443));
}
assert.equal(config.runtime_gateway_alias.gateway_url, 'https://localhost:8090');
assert.equal(config.runtime_gateway_alias.browser_url, expected.origin);
assert.equal(config.client.base, '/console');
assert.equal(config.trusted_issuer.client_id, 'CP_CONSOLE');
const baseline = ['openid', 'profile', 'email', 'ou', 'system', 'org'];
const reads = ['system:project:view', 'system:gateway:view', 'system:serverconfig:view', 'system:configversion:view'];
assert.deepEqual([...config.client.scopes], baseline);
assert.deepEqual([...config.trusted_issuer.scopes], [...baseline, ...reads]);
assert.equal(config.gate_client.scopes, undefined);
JS
  grep -Fq "\"$origin\"" "$TMP/out/csp.yaml"
  if grep -Eq 'hostname: "localhost"|port: 8090' "$TMP/out/config.js" || grep -q localhost "$TMP/out/csp.yaml"; then
    exit 1
  fi
done
# Missing baseline scopes or an unexpected issuer override must fail closed.
cp "$cp_dir/apps/console/config.js" "$TMP/packaged-config.js"
sed '/^    scopes: \[/d' "$TMP/packaged-config.js" > "$cp_dir/apps/console/config.js"
if DP_ORIGIN=https://issuer.example.test /bin/sh -ec "$(cat "$TMP/local.sh")"; then
  echo "missing client baseline scopes accepted" >&2
  exit 1
fi
awk '/^    client_id: "CP_CONSOLE",$/ { print "    scopes: []," } { print }' \
  "$TMP/packaged-config.js" > "$cp_dir/apps/console/config.js"
if DP_ORIGIN=https://issuer.example.test /bin/sh -ec "$(cat "$TMP/local.sh")"; then
  echo "unexpected trusted issuer scopes accepted" >&2
  exit 1
fi
# A preexisting alias must be rejected, rather than silently overridden.
awk '$0 == "  trusted_issuer: {" { print "  runtime_gateway_alias: {}," } { print }' \
  "$TMP/packaged-config.js" > "$cp_dir/apps/console/config.js"
grep -Fxq '  runtime_gateway_alias: {},' "$cp_dir/apps/console/config.js"
if DP_ORIGIN=https://issuer.example.test /bin/sh -ec "$(cat "$TMP/local.sh")"; then
  echo "unexpected runtime alias accepted" >&2
  exit 1
fi
# A different packaged asset layout must not silently ship a broken issuer.
echo 'window.__THUNDERID_RUNTIME_CONFIG__ = {};' > "$cp_dir/apps/console/config.js"
if DP_ORIGIN=https://issuer.example.test /bin/sh -ec "$(cat "$TMP/local.sh")"; then
  echo "missing issuer accepted" >&2
  exit 1
fi
for bad in 'https://user@issuer.test' 'https://issuer.test?query' 'https://issuer.test:99999'; do
  if helm template thunder "$ROOT" -f "$TMP/values.yaml" --set-string "planes.dp.publicUrl=$bad" >/dev/null 2>&1; then
    echo "invalid issuer accepted" >&2
    exit 1
  fi
done

# The browser origin is added only to the DP's read-only CORS layer.
ruby -ryaml -e '
  ARGV.each do |file|
    docs = YAML.load_stream(File.read(file)).compact
    data = docs.find { |x| x["kind"] == "ConfigMap" }.fetch("data")
    cors = YAML.safe_load(data.fetch("cp-console-cors.yaml"))
    abort unless cors == {"resource_type"=>"server_config", "name"=>"cors",
                         "value"=>{"allowedOrigins"=>["https://admin.example.test"]}}
    pod = docs.find { |x| x["kind"] == "Deployment" }.dig("spec","template","spec")
    mount = pod["containers"].first["volumeMounts"].find { |m| m["subPath"] == "cp-console-cors.yaml" }
    abort unless mount && mount["readOnly"] && mount["name"] == "deployment-config" &&
      mount["mountPath"] == "/opt/thunderid-quickstart/dp/config/resources/server_configs/cp-console-cors.yaml"
    setup = docs.find { |x| x["kind"] == "Job" }.dig("spec","template","spec","containers").first
    abort unless setup["volumeMounts"].any? { |m| m["readOnly"] && m["subPath"] == "render-cp-resource.sh" }
    abort unless setup["args"].first.include?("QUICKSTART_SETUP_MARKER")
  end
' "$TMP/rendered.yaml" "$TMP/rendered-upgrade.yaml"

seed="$ROOT/../../backend/cmd/cpserver/idp-bootstrap/control-plane-resource-server.yaml"
render="$ROOT/files/render-cp-resource.sh"
for origin in https://admin.example.test https://cp.example.test:9443; do
  CP_CONSOLE_URL="$origin/console" sh "$render" "$seed" > "$TMP/resource.yaml"
  sed "s|^identifier: https://localhost:8095$|identifier: $origin|" "$seed" > "$TMP/expected.yaml"
  cmp "$TMP/expected.yaml" "$TMP/resource.yaml"
  grep -Fxq "identifier: $origin" "$TMP/resource.yaml"
done
for bad in http://example.test/console https://evil.example/other/console https://user@cp.example/console; do
  if CP_CONSOLE_URL="$bad" sh "$render" "$seed" > /dev/null; then exit 1; fi
done
sed '/handle: view/d' "$seed" > "$TMP/changed.yaml"
if CP_CONSOLE_URL=https://admin.example.test/console sh "$render" "$TMP/changed.yaml" 2>/dev/null; then
  echo "changed resource tree accepted" >&2
  exit 1
fi


# PLN-69: enable the native provider on DP only, using the existing secret env
# mechanism. Bootstrap must not load the REST provider or require its API key.
cat > "$TMP/rest-provider.yaml" <<'YAML'
configuration:
  authnProvider:
    rest:
      enabled: true
      baseUrl: https://provider.dev.example
      credentialTypes: [federated]
extraEnv:
  - name: THUNDERID_WECHAT_PROVIDER_API_KEY
    valueFrom:
      secretKeyRef:
        name: fixture-wechat-provider
        key: api-key
YAML
helm template thunder "$ROOT" --namespace thunder -f "$TMP/values.yaml" -f "$TMP/rest-provider.yaml" > "$TMP/rest-provider-rendered.yaml"
helm template thunder "$ROOT" --namespace thunder --is-upgrade -f "$TMP/values.yaml" -f "$TMP/rest-provider.yaml" > "$TMP/rest-provider-upgrade.yaml"
ruby -ryaml -e '
  docs = ->(path) { YAML.load_stream(File.read(path)).compact }
  data = ->(ds) { ds.find { |x| x["kind"] == "ConfigMap" }.fetch("data") }
  mount = ->(pod) { pod["volumeMounts"].find { |m| m["mountPath"] == "/opt/thunderid-quickstart/dp/deployment.yaml" } }
  base = data.call(docs.call(ARGV[0]))
  baseline_dp = YAML.safe_load(base.fetch("dp-deployment.yaml"))
  abort "default provider must be absent" if baseline_dp.key?("authn_provider") || base.key?("dp-setup-deployment.yaml")
  ARGV[1..].each do |path|
    ds = docs.call(path)
    rendered = data.call(ds)
    dp = YAML.safe_load(rendered.fetch("dp-deployment.yaml"))
    expected = {"rest"=>{"enabled"=>true, "credential_types"=>["federated"],
      "base_url"=>"https://provider.dev.example", "timeout"=>10, "correlation_id_header"=>"X-Correlation-ID",
      "security"=>{"api_key"=>"{{.THUNDERID_WECHAT_PROVIDER_API_KEY}}"}}}
    abort "incorrect DP REST provider" unless dp.delete("authn_provider") == expected
    abort "unrelated DP config changed" unless dp == baseline_dp
    abort "bootstrap DP config changed" unless YAML.safe_load(rendered.fetch("dp-setup-deployment.yaml")) == baseline_dp
    abort "CP or other existing config changed" unless rendered.reject { |k,_| %w[dp-deployment.yaml dp-setup-deployment.yaml].include?(k) } == base.reject { |k,_| k == "dp-deployment.yaml" }
    app = ds.find { |x| x["kind"] == "Deployment" }.dig("spec","template","spec","containers").first
    setup = ds.find { |x| x["kind"] == "Job" }.dig("spec","template","spec","containers").first
    key = "THUNDERID_WECHAT_PROVIDER_API_KEY"
    abort "DP key must be exact Secret ref" unless app.fetch("env").select { |e| e["name"] == key } == [{"name"=>key, "valueFrom"=>{"secretKeyRef"=>{"name"=>"fixture-wechat-provider", "key"=>"api-key"}}}]
    abort "setup must not receive API key" if setup.fetch("env").any? { |e| e["name"] == key }
    abort "incorrect DP config mounts" unless mount.call(app)["subPath"] == "dp-deployment.yaml" && mount.call(setup)["subPath"] == "dp-setup-deployment.yaml"
  end
' "$TMP/rendered.yaml" "$TMP/rest-provider-rendered.yaml" "$TMP/rest-provider-upgrade.yaml"
for bad in missing inline optional duplicate no-base-url no-types no-secret-name no-secret-key; do
  ruby -ryaml -e '
    v = YAML.safe_load(File.read(ARGV[0]))
    e = v.fetch("extraEnv")
    case ARGV[1]
    when "missing"; e.clear
    when "inline"; e[0]["value"] = "fixture-plaintext"
    when "optional"; e[0]["valueFrom"]["secretKeyRef"]["optional"] = true
    when "duplicate"; e << e[0].dup
    when "no-base-url"; v["configuration"]["authnProvider"]["rest"]["baseUrl"] = ""
    when "no-types"; v["configuration"]["authnProvider"]["rest"]["credentialTypes"] = []
    when "no-secret-name"; e[0]["valueFrom"]["secretKeyRef"].delete("name")
    when "no-secret-key"; e[0]["valueFrom"]["secretKeyRef"].delete("key")
    end
    puts YAML.dump(v)
  ' "$TMP/rest-provider.yaml" "$bad" > "$TMP/rest-bad.yaml"
  if helm template thunder "$ROOT" -f "$TMP/values.yaml" -f "$TMP/rest-bad.yaml" > /dev/null 2>"$TMP/rest-bad.err"; then
    echo "invalid REST provider key configuration accepted: $bad" >&2
    exit 1
  fi
  grep -q 'REST authn provider' "$TMP/rest-bad.err"
done

echo "Quickstart Helm render assertions passed."
