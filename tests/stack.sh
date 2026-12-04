#!/usr/bin/env bash
# shellcheck source=scripts/common.sh
source "$(dirname -- "${BASH_SOURCE[0]}")/../scripts/common.sh"

# Exercise the real services with temporary data and a dedicated Compose project.
sandbox=$(mktemp -d)
project=ploos-edge-test-${sandbox##*.}
project=${project,,}
test_compose() {
    docker_local compose --project-name "$project" --env-file /dev/null \
        --file "$BUNDLE_DIR/compose.yaml" "$@"
}
cleanup() {
    local result=$?
    test_compose down || result=1
    # Files written by the containers can be owned by root.
    docker_local run --rm --pull never --network none --entrypoint chown \
        --mount "type=bind,src=$sandbox,dst=/fixture" "$caddy_image" \
        -R "$(id -u):$(id -g)" /fixture || result=1
    rm -rf -- "$sandbox" || result=1
    exit "$result"
}
cat > "$sandbox/test.env" <<'CONFIG'
PLOOS_HOSTNAME=smoke.home.arpa
PLOOS_TIMEZONE=UTC
PLOOS_HTTP_PORT=38080
PLOOS_HTTPS_PORT=38443
CONFIG
load_config "$sandbox/test.env"
PLOOS_DATA_DIR=$sandbox/data
caddy_image=$(test_compose config --images caddy)
trap cleanup EXIT
mkdir -p "$PLOOS_DATA_DIR"/{caddy/{data,config},homepage,uptime-kuma}
cp "$BUNDLE_DIR"/config/homepage/*.yaml "$PLOOS_DATA_DIR/homepage/"

test_compose up --detach --pull never --no-build
ca=caddy:/data/caddy/pki/authorities/local/root.crt
check_https() {
    curl --noproxy '*' --silent --show-error --fail --max-time 3 --cacert "$sandbox/root.crt" \
        --resolve "$1:38443:127.0.0.1" "https://$1:38443$2"
}
wait_for_routes() {
    local attempt
    for (( attempt=0; attempt<40; attempt++ )); do
        if test_compose cp "$ca" "$sandbox/root.crt" >/dev/null 2>&1 &&
            check_https smoke.home.arpa /api/healthcheck >/dev/null 2>&1 &&
            check_https monitor.smoke.home.arpa /setup >/dev/null 2>&1; then
            return 0
        fi
        sleep 2
    done
    test_compose logs
    die "Timed out waiting for both TLS routes."
}
wait_for_routes
cp "$sandbox/root.crt" "$sandbox/original.crt"
homepage_body=$(check_https smoke.home.arpa /)
[[ $homepage_body == *'Ploos Edge'* ]] || die "Homepage did not load the seeded dashboard."
redirect=$(curl --noproxy '*' --silent --show-error --max-time 3 --output /dev/null \
    --write-out '%{http_code} %{redirect_url}' --resolve 'smoke.home.arpa:38080:127.0.0.1' \
    'http://smoke.home.arpa:38080/test?query=1')
[[ $redirect == '308 https://smoke.home.arpa:38443/test?query=1' ]] ||
    die "Unexpected HTTP redirect: $redirect"

test_compose stop
test_compose up --detach --pull never --no-build
wait_for_routes
cmp "$sandbox/original.crt" "$sandbox/root.crt"
printf 'HTTPS routes, HTTP redirect, and CA persistence passed.\n'
