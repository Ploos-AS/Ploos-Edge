# Contributing to Ploos Edge

Open an issue for design changes or bugs and use the [private reporting process](SECURITY.md) for vulnerabilities. Keep pull requests focused. Describe the change, the decisions it depends on, and the validation you ran.

Update affected documentation and the unreleased changelog. Record significant platform decisions in a new architecture decision record (ADR). Link to any earlier ADR the decision supersedes.

Use relative links for repository files. From the repository root, run:

```sh
npx --yes markdownlint-cli@0.45.0 --disable MD013 -- '**/*.md'
```

Check scripts and the example deployment from the repository root:

```sh
shellcheck -x scripts/* tests/*.sh
bash tests/scripts.sh
bash -c 'source scripts/common.sh; load_config .env.example; compose config --quiet; compose pull --policy always'
scripts/validate .env.example
bash tests/stack.sh
```

The runtime checks use cached images or explicitly stage pinned images in local Docker. The smoke test uses a temporary Compose project, temporary data and loopback TCP ports 38080 and 38443. CI also checks required files and scans Git history for secrets. Keep credentials, appliance state, and customer data outside version control.
