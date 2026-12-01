# AgenticIM Client

Multi-platform Flutter client (Web, Windows, macOS, Linux, Android, iOS) for **AgenticIM** — AI-Native open-source instant messaging featuring Pure IM, BYO-Bot, Scoped Account Delegation, and Living Group Apps.

## Prerequisites

- [Flutter SDK](https://docs.flutter.dev/get-started/install) (Dart SDK `^3.13.7`)
- A running server instance (default dev URL: `http://127.0.0.1:8090`)

## Running the Client

Install dependencies first:

```bash
flutter pub get
```

### Live Mode (Connected to Server)

Pass `--dart-define=OPENIM_LIVE=true` and point `OPENIM_SERVER_URL` to your server:

```bash
# Web (Chrome)
flutter run -d chrome \
  --dart-define=OPENIM_LIVE=true \
  --dart-define=OPENIM_SERVER_URL=http://127.0.0.1:8090

# Desktop (windows / macos / linux)
flutter run -d windows \
  --dart-define=OPENIM_LIVE=true \
  --dart-define=OPENIM_SERVER_URL=http://127.0.0.1:8090
```

For production Web builds served from the same origin as the server, pass `--dart-define=OPENIM_SERVER_URL=auto`:

```bash
flutter build web --release \
  --dart-define=OPENIM_LIVE=true \
  --dart-define=OPENIM_SERVER_URL=auto
```

### Preview Mode (Local Seeded Store)

Running without `OPENIM_LIVE=true` starts the client in local preview mode without requiring a live backend:

```bash
flutter run -d chrome
```

## Development & Verification

```bash
flutter analyze
flutter test
```
