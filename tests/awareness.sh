#!/usr/bin/env bash
# Isolated smoke test for the pinned upstream app and the real Edge stack.
# shellcheck source=scripts/common.sh
source "$(dirname -- "${BASH_SOURCE[0]}")/../scripts/common.sh"

[[ $# == 3 ]] || die "Usage: tests/awareness.sh PINNED_AWARENESS_CHECKOUT AWARENESS_PACK_BINARY EDGE_MODULE_BINARY"
source_dir=$(cd -- "$1" && pwd -P)
pack_cli=$(realpath -- "$2")
edge_cli=$(realpath -- "$3")
module=$BUNDLE_DIR/modules/awareness/0.1.0
[[ $(git -C "$source_dir" rev-parse HEAD) == "$(<"$module/source-revision")" ]] ||
    die "Awareness checkout is at a different revision."
[[ -z $(git -C "$source_dir" status --porcelain --untracked-files=all) ]] ||
    die "Use a clean checkout of the pinned Awareness revision."
(cd -- "$module" && sha256sum --check --strict --quiet artifacts.sha256)
(cd -- "$source_dir" && sha256sum --check --strict --quiet "$module/upstream.sha256")

sandbox=$(mktemp -d)
suffix=${sandbox##*.}
project=ploos-edge-awareness-${suffix,,}
edge() {
    docker_local compose --project-name "$project" --env-file /dev/null \
        --file "$BUNDLE_DIR/compose.yaml" --file "$module/compose.edge.yaml" "$@"
}
awareness() {
    docker_local compose --project-name "$project-app" --env-file /dev/null \
        --file "$source_dir/compose.yaml" --file "$module/compose.application.yaml" "$@"
}
cleanup() {
    local result=$?
    trap - EXIT
    if (( result != 0 )) && [[ ${started:-no} == yes ]]; then
        awareness ps --all || true
        edge ps --all || true
    fi
    if [[ ${started:-no} == yes ]]; then
        awareness down --timeout 10 || result=1
        edge down --timeout 10 || result=1
        docker_local run --rm --pull never --network none --entrypoint chown \
            --mount "type=bind,src=$sandbox,dst=/fixture" "$caddy_image" \
            -R "$(id -u):$(id -g)" /fixture || result=1
    fi
    rm -rf -- "$sandbox" || result=1
    exit "$result"
}
trap cleanup EXIT

cat > "$sandbox/test.env" <<'CONFIG'
PLOOS_HOSTNAME=pilot.home.arpa
PLOOS_HTTP_PORT=38081
PLOOS_HTTPS_PORT=38444
CONFIG
load_config "$sandbox/test.env"
export PLOOS_CONFIG_DIR=$sandbox/proxy PLOOS_DATA_DIR=$sandbox/edge
export AWARENESS_DATA_DIR=$sandbox/awareness AWARENESS_PROXY_NETWORK=$project-ingress
export AWARENESS_LOCALE=nb AWARENESS_TZ=Europe/Oslo AWARENESS_PROXY_USER=awareness-smoke
export AWARENESS_GLANCE_URL=https://awareness.$PLOOS_HOSTNAME:$PLOOS_HTTPS_PORT
export AWARENESS_FRESHRSS_URL=https://freshrss.$PLOOS_HOSTNAME:$PLOOS_HTTPS_PORT
export AWARENESS_PROXY_HASH=placeholder-for-image-staging

mkdir -p "$PLOOS_CONFIG_DIR" "$PLOOS_DATA_DIR"/{caddy/{data,config},homepage,uptime-kuma}
mkdir -p "$AWARENESS_DATA_DIR"/freshrss/{data,extensions}
cat "$BUNDLE_DIR/config/Caddyfile" "$module/proxy/Caddyfile.fragment" > "$PLOOS_CONFIG_DIR/Caddyfile"
cp "$BUNDLE_DIR"/config/homepage/*.yaml "$PLOOS_DATA_DIR/homepage/"
cat "$module/homepage/$AWARENESS_LOCALE.yaml" >> "$PLOOS_DATA_DIR/homepage/services.yaml"
"$module/export-profile" "$source_dir" "$pack_cli" small-business > "$sandbox/subscriptions.opml"
grep -q 'xmlUrl=' "$sandbox/subscriptions.opml"
for profile in norway it-professional; do
    "$module/export-profile" "$source_dir" "$pack_cli" "$profile" > "$sandbox/$profile.opml"
    grep -q 'xmlUrl=' "$sandbox/$profile.opml"
done
if "$module/export-profile" "$source_dir" "$pack_cli" sirdal-church > /dev/null 2>&1; then
    die "An illustrative profile was accepted for export."
fi

caddy_image=$(edge config --images caddy)
edge pull --policy always
awareness pull --policy always
password=$(openssl rand -hex 20)
AWARENESS_PROXY_HASH=$(docker_local run --rm --pull never --network none "$caddy_image" caddy hash-password --plaintext "$password")
edge config --format json > "$sandbox/edge.json"
awareness config --format json > "$sandbox/app.json"
docker_local compose --project-name "$project-app" --env-file /dev/null \
    --file "$source_dir/compose.yaml" --file "$module/compose.application.yaml" \
    --file "$module/compose.feeds-egress.yaml" config --format json > "$sandbox/egress.json"
"$edge_cli" inspect --dir "$BUNDLE_DIR/modules" ploos.awareness 0.1.0 > "$sandbox/manifest.json"
python3 "$BUNDLE_DIR/tests/awareness-config.py" "$sandbox"

started=yes
edge up --detach --pull never --no-build
awareness up --detach --pull never --no-build --wait --wait-timeout 180
docker_local network inspect --format '{{.Internal}}' "$AWARENESS_PROXY_NETWORK" | grep -qx true
for network in observations cache; do
    docker_local network inspect --format '{{.Internal}}' "${project}-app_$network" | grep -qx true
done

https() {
    local host=$1 path=$2
    shift 2
    curl --noproxy '*' --silent --show-error --max-time 6 --cacert "$sandbox/root.crt" \
        --resolve "$host:$PLOOS_HTTPS_PORT:127.0.0.1" "$@" "https://$host:$PLOOS_HTTPS_PORT$path"
}
wait_for_edge() {
    local attempt
    for (( attempt=0; attempt<40; attempt++ )); do
        if edge cp caddy:/data/caddy/pki/authorities/local/root.crt "$sandbox/root.crt" >/dev/null 2>&1 &&
            https "$PLOOS_HOSTNAME" /api/healthcheck --fail >/dev/null 2>&1 &&
            https "monitor.$PLOOS_HOSTNAME" /setup --fail >/dev/null 2>&1; then
            return
        fi
        sleep 2
    done
    die "Edge Homepage or Uptime Kuma did not respond through shared Caddy."
}
wait_for_edge
for host in "awareness.$PLOOS_HOSTNAME" "freshrss.$PLOOS_HOSTNAME"; do
    code=$(https "$host" / --output /dev/null --write-out '%{http_code}')
    [[ $code == 401 ]] || die "$host did not require ingress authentication."
    redirect=$(curl --noproxy '*' --silent --show-error --max-time 6 --output /dev/null \
        --write-out '%{http_code} %{redirect_url}' --resolve "$host:$PLOOS_HTTP_PORT:127.0.0.1" \
        "http://$host:$PLOOS_HTTP_PORT/probe?check=1")
    [[ $redirect == "308 https://$host:$PLOOS_HTTPS_PORT/probe?check=1" ]] ||
        die "$host did not redirect plaintext requests to the configured HTTPS port."
done
dashboard=$(https "awareness.$PLOOS_HOSTNAME" / --fail --location --user "$AWARENESS_PROXY_USER:$password")
[[ $dashboard == *'Ploos Awareness'* && $dashboard == *'I dag'* ]] || die "Norwegian Glance dashboard is unavailable."
reader=$(https "freshrss.$PLOOS_HOSTNAME" / --fail --location --user "$AWARENESS_PROXY_USER:$password")
[[ $reader == *FreshRSS* ]] || die "FreshRSS did not respond through Caddy."
links=$(https "$PLOOS_HOSTNAME" /api/services --fail)
[[ $links == *"$AWARENESS_GLANCE_URL"* && $links == *"$AWARENESS_FRESHRSS_URL"* &&
    $links == *"$PLOOS_MONITOR_AUTHORITY"* ]] || die "Homepage links are missing."
for endpoint in http://rss-bridge/ http://rsshub:1200/; do
    awareness exec -T glance wget -q -T 5 -O /dev/null "$endpoint"
    if edge exec -T caddy wget -q -T 3 -O /dev/null "$endpoint" >/dev/null 2>&1; then
        die "A private Awareness generator is reachable from Edge Caddy."
    fi
done
if awareness exec -T glance wget -q -T 3 -O /dev/null http://homepage:3000/ >/dev/null 2>&1; then
    die "Glance reached the Edge Homepage backend."
fi

awareness exec -T freshrss sh -ec '
    printf "test-data" > /var/www/FreshRSS/data/edge-persistence-test
    printf "test-extension" > /var/www/FreshRSS/extensions/edge-persistence-test
'
awareness down --timeout 10
export AWARENESS_LOCALE=en
awareness up --detach --pull never --no-build --wait --wait-timeout 180
# The substitutions below run in the container.
# shellcheck disable=SC2016
awareness exec -T freshrss sh -ec '
    test "$(cat /var/www/FreshRSS/data/edge-persistence-test)" = test-data
    test "$(cat /var/www/FreshRSS/extensions/edge-persistence-test)" = test-extension
'
dashboard=$(https "awareness.$PLOOS_HOSTNAME" / --fail --location --user "$AWARENESS_PROXY_USER:$password")
[[ $dashboard == *'Today'* ]] || die "English Glance dashboard is unavailable."
wait_for_edge
printf 'Awareness routes, Homepage links, internal generators, isolation and persistence passed.\n'
