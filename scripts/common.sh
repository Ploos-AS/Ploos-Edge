#!/usr/bin/env bash
# Shared by the Ploos Edge lifecycle scripts.
set -euo pipefail

BUNDLE_DIR=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
INSTALL_DIR=/opt/ploos-edge
CONFIG_DIR=/etc/ploos-edge
DATA_DIR=/var/lib/ploos-edge
# Used by install and preflight.
# shellcheck disable=SC2034
LOG_DIR=/var/log/ploos-edge

die() { printf 'Ploos Edge: %s\n' "$*" >&2; exit 1; }

is_ipv4() {
    local octet
    local -a octets
    [[ $1 =~ ^(0|[1-9][0-9]{0,2})(\.(0|[1-9][0-9]{0,2})){3}$ ]] || return 1
    IFS=. read -r -a octets <<< "$1"
    for octet in "${octets[@]}"; do
        (( octet <= 255 )) || return 1
    done
}

default_env() {
    if [[ -e $CONFIG_DIR/edge.env || $BUNDLE_DIR == "$INSTALL_DIR" ]]; then
        printf '%s\n' "$CONFIG_DIR/edge.env"
    else
        printf '%s\n' "$BUNDLE_DIR/.env.example"
    fi
}

load_config() {
    local file=$1 line key label port bind
    local -A values=()
    [[ -f $file && -r $file ]] || die "Cannot read configuration file $file."
    while IFS= read -r line || [[ -n $line ]]; do
        [[ $line =~ ^[[:space:]]*(#.*)?$ ]] && continue
        [[ $line =~ ^(PLOOS_HOSTNAME|PLOOS_TIMEZONE|PLOOS_(HTTP|HTTPS)_(BIND|PORT))=([A-Za-z0-9_./+-]+)$ ]] ||
            die "Invalid configuration entry in $file. Use unquoted KEY=value lines."
        key=${BASH_REMATCH[1]}
        [[ ! -v 'values[$key]' ]] || die "Duplicate $key in $file."
        values[$key]=${BASH_REMATCH[4]}
    done < "$file"

    PLOOS_HOSTNAME=${values[PLOOS_HOSTNAME]:-edge.home.arpa}
    PLOOS_TIMEZONE=${values[PLOOS_TIMEZONE]:-Europe/Oslo}
    PLOOS_HTTP_BIND=${values[PLOOS_HTTP_BIND]:-127.0.0.1}
    PLOOS_HTTP_PORT=${values[PLOOS_HTTP_PORT]:-80}
    PLOOS_HTTPS_BIND=${values[PLOOS_HTTPS_BIND]:-127.0.0.1}
    PLOOS_HTTPS_PORT=${values[PLOOS_HTTPS_PORT]:-443}

    [[ $PLOOS_HOSTNAME == *.* && ${#PLOOS_HOSTNAME} -le 245 &&
        $PLOOS_HOSTNAME =~ [a-z] && $PLOOS_HOSTNAME != .* && $PLOOS_HOSTNAME != *. ]] ||
        die "PLOOS_HOSTNAME must be a lowercase DNS name."
    local -a labels
    IFS=. read -r -a labels <<< "$PLOOS_HOSTNAME"
    for label in "${labels[@]}"; do
        [[ $label =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ ]] ||
            die "Invalid DNS label in PLOOS_HOSTNAME."
    done
    [[ $PLOOS_TIMEZONE =~ ^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$ &&
        -f /usr/share/zoneinfo/$PLOOS_TIMEZONE &&
        $(head -c 4 "/usr/share/zoneinfo/$PLOOS_TIMEZONE") == TZif ]] ||
        die "PLOOS_TIMEZONE must identify an installed IANA time zone."
    for bind in "$PLOOS_HTTP_BIND" "$PLOOS_HTTPS_BIND"; do
        is_ipv4 "$bind" || die "HTTP and HTTPS bindings must be IPv4 addresses."
    done
    for port in "$PLOOS_HTTP_PORT" "$PLOOS_HTTPS_PORT"; do
        if [[ ! $port =~ ^[1-9][0-9]{0,4}$ ]] || (( port > 65535 )); then
            die "HTTP and HTTPS ports must be integers from 1 to 65535."
        fi
    done
    [[ $PLOOS_HTTP_PORT != "$PLOOS_HTTPS_PORT" ]] || die "HTTP and HTTPS must use different ports."

    PLOOS_HOMEPAGE_AUTHORITY=$PLOOS_HOSTNAME
    if [[ $PLOOS_HTTPS_PORT != 443 ]]; then
        PLOOS_HOMEPAGE_AUTHORITY+=:$PLOOS_HTTPS_PORT
    fi
    PLOOS_MONITOR_AUTHORITY=monitor.$PLOOS_HOMEPAGE_AUTHORITY
    PLOOS_CONFIG_DIR=$BUNDLE_DIR/config
    if [[ $BUNDLE_DIR == "$INSTALL_DIR" ]]; then
        PLOOS_CONFIG_DIR=$CONFIG_DIR
    fi
    PLOOS_DATA_DIR=$DATA_DIR
    export PLOOS_HOSTNAME PLOOS_TIMEZONE PLOOS_HTTP_BIND PLOOS_HTTP_PORT PLOOS_HTTPS_BIND PLOOS_HTTPS_PORT
    export PLOOS_HOMEPAGE_AUTHORITY PLOOS_MONITOR_AUTHORITY PLOOS_CONFIG_DIR PLOOS_DATA_DIR
}

docker_local() {
    env -u DOCKER_CONTEXT docker --host unix:///var/run/docker.sock "$@"
}

compose() {
    COMPOSE_REMOVE_ORPHANS=false docker_local compose --project-name ploos-edge \
        --env-file /dev/null --file "$BUNDLE_DIR/compose.yaml" "$@"
}

load_installed() {
    [[ $BUNDLE_DIR == "$INSTALL_DIR" ]] || die "Run this command from $INSTALL_DIR/scripts after installation."
    load_config "$CONFIG_DIR/edge.env"
}

validate_stack() {
    local image
    compose config --quiet
    # Validate Caddy with disposable storage so local CA keys are untouched.
    image=$(compose config --images caddy)
    docker_local run --rm --pull never --network none --read-only \
        --security-opt no-new-privileges --tmpfs /data --tmpfs /config \
        --mount "type=bind,src=$PLOOS_CONFIG_DIR/Caddyfile,dst=/etc/caddy/Caddyfile,readonly" \
        --env PLOOS_HOSTNAME --env PLOOS_HTTPS_PORT "$image" \
        caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
}
