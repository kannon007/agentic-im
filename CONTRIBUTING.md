# Contributing to AgenticIM

Thank you for your interest in contributing to **AgenticIM**! Before opening an issue or pull request, please review our core design principles and local development workflow below.

By participating in this project, you agree to abide by our [Code of Conduct](CODE_OF_CONDUCT.md).

## Architectural Red Lines

AgenticIM is an AI-native open-source pure IM — **not** an ERP dashboard, OA portal, or hosted LLM platform. All contributions must uphold these invariants:

1. **Zero Platform AI**: `agentic-im-server` must never call LLMs, embed model SDKs, or store user model API keys. All AI capabilities live externally in user-owned Bots or bridges over the public protocol.
2. **Pure IM First**: Keep the client clean, fast, and focused on pure conversation (~85% viewport focus). Do not add persistent multi-column dashboards, DevOps/token telemetry jargon in end-user UI, or social read receipts.
3. **Zero Plaintext Secrets & Portable Paths**: Never commit passwords, API keys, private keys, tokens, or machine-specific absolute home-directory paths. Use environment variables and `.env.example` placeholders.
4. **Preserve Zero-Trust Security Boundaries**: Never weaken `Human-Only` enforcement, `Owner-Gate` approvals, `delivery_scope` isolation, `hop_count` circuit breakers, `external_web` minimal context, or `playable_html` sandboxing (no `allow-same-origin` on `srcdoc`).
5. **Document-First SSOT**: Align protocol, architecture, and UI changes with our authoritative specs:
   - [docs/PRODUCT_AND_UI_SPEC.md](docs/PRODUCT_AND_UI_SPEC.md)
   - [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)
   - [docs/DEV_AND_TEST_PLAN.md](docs/DEV_AND_TEST_PLAN.md)
   - [prototypes/open-im-prototype.html](prototypes/open-im-prototype.html)
   - [AGENTS.md](AGENTS.md)
6. **Real End-to-End Verification**: Do not submit regex/placeholder fakes posing as real AI or untested stubs marked as complete. Clean up obsolete code, schemas, and temporary files in the same PR.

## Prerequisites

- **Go**: `1.24+` (pure-Go builds, `CGO_ENABLED=0` compatible)
- **Flutter**: `stable` channel (Dart SDK `^3.13.7`)
- **Python**: `3.12+` with `jsonschema` (optional, for validating `protocol/*.schema.json` and `apps-registry/*.appspec.json`)
- **Docker / PostgreSQL 16+**: optional, for running the PostgreSQL `EventStore` conformance tests and Docker Compose stack

## Running Tests Locally

### 1. Go Server Kernel, Pebble & Zero-Mock E2E

```bash
cd server
go test -race -count=1 -v ./...
go vet ./...
go build ./cmd/agentic-im-server
```

To run the PostgreSQL 16 `EventStore` conformance & concurrency tests against a local Postgres instance:

```bash
cd server
OPENIM_TEST_POSTGRES_DSN="postgres://openim_test@127.0.0.1:5432/openim_test?sslmode=disable" \
  go test -race -count=1 -v ./internal/adapters/postgres/...
```

### 2. Reference Bot & Agentic Bridge

```bash
# Unprivileged reference starter-bot
cd bridges/starter-bot
go test -count=1 -v ./...
go vet ./...
go build .

# Unified Codex / OpenClaw daemon & stdio MCP bridge
cd ../agentic-bridge
go test -race -count=1 -v ./...
go vet ./...
go build .
```

### 3. Multi-Platform Flutter Client

```bash
cd client
flutter pub get
flutter analyze
flutter test
```

### 4. Protocol JSON Schemas & AppSpec Validation

```bash
python -m pip install jsonschema
python -c "
import glob, json, jsonschema
for p in sorted(glob.glob('protocol/*.schema.json')):
    jsonschema.Draft202012Validator.check_schema(json.load(open(p, encoding='utf-8')))
schema = json.load(open('protocol/appspec.schema.json', encoding='utf-8'))
v = jsonschema.Draft202012Validator(schema)
for p in sorted(glob.glob('apps-registry/*.appspec.json')):
    v.validate(json.load(open(p, encoding='utf-8')))
print('All protocol schemas and AppSpecs valid.')
"
```

## Pull Request Guidelines

1. **Fork & Branch**: Fork `github.com/kannon007/agentic-im` and create a focused feature or fix branch from `main`.
2. **Keep PRs Focused**: One clear change per PR. For major architectural, protocol, or UI changes, open an issue first to align on the design.
3. **Update Tests & Docs**: Add unit/integration tests covering new behavior or bug fixes, and keep `protocol/*.schema.json`, `docs/`, and `README*.md` in sync.
4. **Verify Locally Before Pushing**: Ensure all relevant test commands above (`go test -race`, `go vet`, `flutter analyze`, `flutter test`) pass cleanly with zero warnings and zero secret/path hygiene issues.
5. **Licensing**: By submitting a contribution, you agree that your work is licensed under the [Apache License, Version 2.0](LICENSE).
