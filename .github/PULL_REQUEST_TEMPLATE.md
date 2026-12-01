## Summary

Briefly explain what this PR changes and why.

## Related Issue

Closes #(issue)

## Type of Change

- [ ] Bug fix (non-breaking change fixing an issue)
- [ ] New feature (non-breaking change adding functionality)
- [ ] Breaking change (protocol, schema, or behavior change)
- [ ] Documentation / Governance / CI / Deployment

## Verification

Describe how you verified this change (commands run, storage drivers tested, client platforms checked):

- [ ] `cd server && go test -race -count=1 ./... && go vet ./... && go build ./cmd/agentic-im-server`
- [ ] `cd bridges/starter-bot && go test -count=1 ./... && go vet ./... && go build .`
- [ ] `cd bridges/agentic-bridge && go test -race -count=1 ./... && go vet ./... && go build .`
- [ ] `cd client && flutter analyze && flutter test`
- [ ] Protocol schemas & `apps-registry` validated (if modified)

## Checklist

- [ ] Code aligns with **Zero Platform AI** and **Pure IM First** invariants (`AGENTS.md`).
- [ ] Security boundaries (`Human-Only`, `Owner-Gate`, `delivery_scope`, HTML/Web sandboxing) remain intact.
- [ ] Zero plaintext secrets, tokens, private keys, or machine-specific local paths are committed.
- [ ] Relevant documentation (`docs/`, `README.md`, `README_CN.md`, `protocol/`) is updated.
- [ ] Obsolete code or temporary artifacts introduced/replaced by this change have been cleaned up.
