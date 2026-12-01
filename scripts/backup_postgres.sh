#!/usr/bin/env bash
# Parameterized PostgreSQL backup and checksum-verified restore helper for AgenticIM.
set -euo pipefail

DSN="${OPENIM_POSTGRES_DSN:-${DATABASE_URL:-}}"
DOCKER_CONTAINER=""
PG_USER="${POSTGRES_USER:-openim}"
PG_DB="${POSTGRES_DB:-openim}"
BACKUP_ROOT="${OPENIM_BACKUP_DIR:-./scratch/backups/postgres}"
RETENTION="7"
RESTORE_MODE="0"
SNAPSHOT_FILE=""

usage() {
  cat <<'EOF'
Usage:
  backup_postgres.sh [--dsn DSN | --docker-container CONTAINER] [--backup-root DIR] [--retention N]
  backup_postgres.sh --restore --snapshot FILE [--dsn DSN | --docker-container CONTAINER]

Options:
  --dsn DSN                   PostgreSQL connection URL (falls back to $OPENIM_POSTGRES_DSN or $DATABASE_URL)
  --docker-container NAME     Run pg_dump/pg_restore inside a running Docker Postgres container
  --user USER                 Postgres user when using --docker-container (default: $POSTGRES_USER or openim)
  --db NAME                   Postgres database when using --docker-container (default: $POSTGRES_DB or openim)
  --backup-root DIR           Backup destination directory (default: ./scratch/backups/postgres)
  --retention N               Number of recent backups to retain (default: 7)
  --restore                   Restore database from --snapshot dump file after verifying SHA-256
  --snapshot FILE             Path to .dump snapshot file for --restore
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --dsn) DSN="$2"; shift 2 ;;
    --docker-container) DOCKER_CONTAINER="$2"; shift 2 ;;
    --user) PG_USER="$2"; shift 2 ;;
    --db) PG_DB="$2"; shift 2 ;;
    --backup-root) BACKUP_ROOT="$2"; shift 2 ;;
    --retention) RETENTION="$2"; shift 2 ;;
    --restore) RESTORE_MODE="1"; shift ;;
    --snapshot) SNAPSHOT_FILE="$2"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Unknown argument: $1" >&2; usage; exit 1 ;;
  esac
done

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

require_target() {
  if [[ -z "$DOCKER_CONTAINER" && -z "$DSN" ]]; then
    echo "Either --dsn ($OPENIM_POSTGRES_DSN) or --docker-container is required." >&2
    exit 1
  fi
}

if [[ "$RESTORE_MODE" == "1" ]]; then
  require_target
  if [[ -z "$SNAPSHOT_FILE" ]]; then
    echo "--snapshot is required with --restore" >&2
    exit 1
  fi
  if [[ ! -f "$SNAPSHOT_FILE" ]]; then
    echo "Snapshot file not found: $SNAPSHOT_FILE" >&2
    exit 1
  fi
  CHECKSUM_FILE="${SNAPSHOT_FILE}.sha256"
  if [[ ! -f "$CHECKSUM_FILE" ]]; then
    echo "Missing checksum file: $CHECKSUM_FILE" >&2
    exit 1
  fi
  expected="$(awk '{print $1}' "$CHECKSUM_FILE" | head -n 1)"
  actual="$(sha256_file "$SNAPSHOT_FILE")"
  if [[ "$actual" != "$expected" ]]; then
    echo "SHA-256 mismatch for $SNAPSHOT_FILE: expected=$expected actual=$actual" >&2
    exit 1
  fi

  if [[ -n "$DOCKER_CONTAINER" ]]; then
    docker exec -i "$DOCKER_CONTAINER" pg_restore -U "$PG_USER" -d "$PG_DB" --clean --if-exists --no-owner --no-privileges < "$SNAPSHOT_FILE"
  else
    pg_restore --dbname="$DSN" --clean --if-exists --no-owner --no-privileges "$SNAPSHOT_FILE"
  fi
  echo "RESTORE_OK snapshot=$SNAPSHOT_FILE"
  exit 0
fi

require_target
if [[ "$RETENTION" -lt 1 ]]; then
  echo "Retention must be >= 1" >&2
  exit 1
fi

mkdir -p "$BACKUP_ROOT"
ts="$(date +%Y%m%d-%H%M%S)"
OUT_FILE="$BACKUP_ROOT/openim-${ts}.dump"
idx=0
while [[ -e "$OUT_FILE" ]]; do
  idx=$((idx + 1))
  OUT_FILE="$BACKUP_ROOT/openim-${ts}-${idx}.dump"
done

if [[ -n "$DOCKER_CONTAINER" ]]; then
  docker exec "$DOCKER_CONTAINER" pg_dump -U "$PG_USER" -d "$PG_DB" -Fc > "$OUT_FILE"
else
  pg_dump "$DSN" -Fc -f "$OUT_FILE"
fi

hash="$(sha256_file "$OUT_FILE")"
printf '%s  %s\n' "$hash" "$(basename "$OUT_FILE")" > "${OUT_FILE}.sha256"

mapfile -t dumps < <(find "$BACKUP_ROOT" -maxdepth 1 -type f -name 'openim-*.dump' | sort -r)
if [[ "${#dumps[@]}" -gt "$RETENTION" ]]; then
  for old in "${dumps[@]:$RETENTION}"; do
    rm -f "$old" "${old}.sha256"
  done
fi

echo "BACKUP_OK snapshot=$OUT_FILE sha256=$hash retention=$RETENTION"
