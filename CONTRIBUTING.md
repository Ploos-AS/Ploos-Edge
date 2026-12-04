# Contributing to Ploos Edge

Open an issue for design changes or bugs and use the [private reporting process](SECURITY.md) for vulnerabilities. Keep pull requests focused. Describe the change, the decisions it depends on, and the validation you ran.

Update affected documentation and the unreleased changelog. Record significant platform decisions in a new architecture decision record (ADR). Link to any earlier ADR the decision supersedes.

Use relative links for repository files. From the repository root, run:

```sh
npx --yes markdownlint-cli@0.45.0 --disable MD013 -- '**/*.md'
```

CI also verifies that the required foundation files exist and are nonempty. Keep credentials, appliance state, and customer data outside version control.
