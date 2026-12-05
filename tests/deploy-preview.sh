#!/usr/bin/env bash
# Runs real read-only Deploy commands against an isolated fixture.
set -euo pipefail
[[ $# == 2 ]] || { printf 'Usage: tests/deploy-preview.sh DEPLOY_CHECKOUT AWARENESS_CHECKOUT\n' >&2; exit 2; }
edge=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
deploy=$(cd -- "$1" && pwd -P)
awareness=$(cd -- "$2" && pwd -P)
bundle=$edge/modules/awareness/0.1.0
revision=4771e8f0aa93f200b81cb57c2c552f09486da5f9
[[ $(git -C "$deploy" rev-parse HEAD) == "$revision" ]]
[[ -z $(git -C "$deploy" status --porcelain --untracked-files=all) ]]
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT

mkdir -m 0700 -- "$scratch/state" "$scratch/bundle"
cp -R "$bundle/." "$scratch/bundle/"
mkdir -- "$scratch/bundle/upstream"
git -C "$awareness" archive "$(<"$bundle/source-revision")" | tar -xf - -C "$scratch/bundle/upstream"
(
    cd -- "$deploy"
    CGO_ENABLED=0 go build -buildvcs=true -trimpath -mod=readonly -o "$scratch/ploos-deploy" ./cmd/ploos-deploy
    chmod 0500 "$scratch/ploos-deploy"
)
(
    cd -- "$edge"
    go build -buildvcs=false -mod=readonly -o "$scratch/ploos-edge-module" ./cmd/ploos-edge-module
)
cp "$edge/tests/fixtures/awareness-deploy-site.json" "$scratch/site.json"
deploy_pin=$(sha256sum "$scratch/ploos-deploy")
bundle_pin=$(sha256sum "$scratch/bundle/artifacts.sha256")
preview() {
    "$scratch/ploos-edge-module" deploy-preview --dir "$edge/modules" --state-dir "$scratch/state" \
        --site "$scratch/site.json" --bundle "$scratch/bundle" --bundle-sha256 "${bundle_pin%% *}" \
        --deploy-bin "$scratch/ploos-deploy" --deploy-sha256 "${deploy_pin%% *}" "$@" install ploos.awareness 0.1.0
}
preview > "$scratch/review.json"
jq -e '
    .executionSupported == false and
    (.edgePlan.blockers | length == 1) and
    (.deployPlan | startswith("DRY RUN ONLY")) and
    (.deployRender | contains("127.0.0.1:18083:8080"))
' "$scratch/review.json" >/dev/null
review_pin=$(jq -er .reviewSha256 "$scratch/review.json")
preview --expect-sha256 "$review_pin" > "$scratch/repeated.json"
cmp "$scratch/review.json" "$scratch/repeated.json"

jq '.capacity.cpuMillis += 1' "$scratch/site.json" > "$scratch/changed.json"
mv "$scratch/changed.json" "$scratch/site.json"
if preview --expect-sha256 "$review_pin" > "$scratch/unexpected.json" 2>"$scratch/error"; then
    printf 'A changed site matched the reviewed plan.\n' >&2
    exit 1
fi
grep -q 'review drift' "$scratch/error"
[[ ! -s $scratch/unexpected.json ]]
[[ ! -e $scratch/state/modules-state.json ]]
printf 'Pinned Deploy plan/render, review drift and untouched Edge inventory passed.\n'
