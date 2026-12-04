#!/usr/bin/env bash
# shellcheck source=scripts/common.sh
source "$(dirname -- "${BASH_SOURCE[0]}")/../scripts/common.sh"

fixture=$(mktemp)
trap 'rm -f -- "$fixture"' EXIT

load_config "$BUNDLE_DIR/.env.example"
[[ $PLOOS_TIMEZONE == Europe/Oslo && $PLOOS_HTTP_BIND == 127.0.0.1 &&
    $PLOOS_HOMEPAGE_AUTHORITY == edge.home.arpa &&
    $PLOOS_MONITOR_AUTHORITY == monitor.edge.home.arpa ]]

printf '%s\n' PLOOS_HOSTNAME=office.example.test PLOOS_TIMEZONE=UTC PLOOS_HTTPS_PORT=8443 > "$fixture"
export PLOOS_HOSTNAME=ignored.example.test
load_config "$fixture"
[[ $PLOOS_HOSTNAME == office.example.test && $PLOOS_MONITOR_AUTHORITY == monitor.office.example.test:8443 &&
    $PLOOS_HOMEPAGE_AUTHORITY == office.example.test:8443 && $PLOOS_TIMEZONE == UTC ]]

reject() {
    printf '%s\n' "$@" > "$fixture"
    if (load_config "$fixture") >/dev/null 2>&1; then
        die "Invalid test input was accepted."
    fi
}

# The parser must reject this literal without executing it.
# shellcheck disable=SC2016
reject 'PLOOS_HOSTNAME=$(id)'
reject 'PLOOS_HOSTNAME=edge..test'
reject 'PLOOS_HOSTNAME=edge.test.'
reject 'PLOOS_TIMEZONE=../../etc/passwd'
reject 'PLOOS_TIMEZONE=zone.tab'
reject 'PLOOS_HTTP_BIND=256.1.1.1'
reject 'PLOOS_HTTP_BIND=127.00.0.1'
reject 'PLOOS_HTTP_PORT=65536'
reject 'PLOOS_HTTP_PORT=080'
reject 'PLOOS_HTTP_PORT=443'
reject 'PLOOS_HTTP_PORT=8080' 'PLOOS_HTTP_PORT=8081'
reject 'COMPOSE_FILE=untrusted.yaml'

printf 'Lifecycle configuration tests passed.\n'

# Source the file operations directly and keep all writes in a temporary tree.
# shellcheck source=scripts/install
source "$BUNDLE_DIR/scripts/install"
install_root=$(mktemp -d)
trap 'rm -f -- "$fixture"; rm -rf -- "$install_root"' EXIT
INSTALL_DIR=$install_root/opt
CONFIG_DIR=$install_root/etc
DATA_DIR=$install_root/data
LOG_DIR=$install_root/log

if (confirm_install <<< 'no') >/dev/null 2>&1; then
    die "Installation accepted an incorrect confirmation."
fi
[[ ! -e $INSTALL_DIR && ! -e $CONFIG_DIR && ! -e $DATA_DIR && ! -e $LOG_DIR ]]
confirm_install <<< 'INSTALL' >/dev/null
(install_files)
printf '%s\n' PLOOS_HOSTNAME=changed.home.arpa > "$CONFIG_DIR/edge.env"
printf '%s\n' 'title: Local dashboard' > "$DATA_DIR/homepage/settings.yaml"
(install_files)
[[ $(< "$CONFIG_DIR/edge.env") == PLOOS_HOSTNAME=changed.home.arpa ]]
[[ $(< "$DATA_DIR/homepage/settings.yaml") == 'title: Local dashboard' ]]
[[ -x $INSTALL_DIR/scripts/start && -d $DATA_DIR/uptime-kuma && -d $LOG_DIR ]]

printf '%s\n' 'Different bundle' > "$INSTALL_DIR/compose.yaml"
if (install_files) >/dev/null 2>&1; then
    die "Installer overwrote a different installed bundle."
fi
[[ $(< "$INSTALL_DIR/compose.yaml") == 'Different bundle' ]]
printf 'Installation confirmation and idempotence tests passed.\n'
