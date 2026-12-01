#!/usr/bin/env bash
# Parameterized Pebble snapshot backup and checksum-verified restore helper for AgenticIM.
set -euo pipefail

SOURCE_DIR="${OPENIM_PEBBLE_DIR:-./scratch/live_pebble}"
BACKUP_ROOT="${OPENIM_BACKUP_DIR:-./scratch/backups/pebble}"
RETENTION="7"
RESTORE_MODE="0"
SNAPSHOT_DIR=""
TARGET_DIR=""

usage() {
  cat <<'EOF'
Usage:
  backup_pebble.sh [--source DIR] [--backup-root DIR] [--retention N]
  backup_pebble.sh --restore --snapshot DIR [--target DIR]
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --source) SOURCE_DIR="$2"; shift 2 ;;
    --backup-root) BACKUP_ROOT="$2"; shift 2 ;;
    --retention) RETENTION="$2"; shift 2 ;;
    --restore) RESTORE_MODE="1"; shift ;;
    --snapshot) SNAPSHOT_DIR="$2"; shift 2 ;;
    --target) TARGET_DIR="$2"; shift 2 ;;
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

if [[ "$RESTORE_MODE" == "1" ]]; then
  if [[ -z "$SNAPSHOT_DIR" ]]; then
    echo "--snapshot is required with --restore" >&2
    exit 1
  fi
  if [[ -z "$TARGET_DIR" ]]; then
    TARGET_DIR="$SOURCE_DIR"
  fi
  MANIFEST="$SNAPSHOT_DIR/manifest.sha256"
  if [[ ! -f "$MANIFEST" ]]; then
    echo "Missing manifest: $MANIFEST" >&2
    exit 1
  fi

  count=0
  while IFS= read -r line; do
    [[ -z "$line" ]] && continue
    expected="${line%% *}"
    rel="${line#* }"
    rel="${rel# }"
    file="$SNAPSHOT_DIR/$rel"
    if [[ ! -f "$file" ]]; then
      echo "Missing snapshot file: $rel" >&2
      exit 1
    fi
    actual="$(sha256_file "$file")"
    if [[ "$actual" != "$expected" ]]; then
      echo "SHA-256 mismatch for $rel: expected=$expected actual=$actual" >&2
      exit 1
    fi
    count=$((count + 1))
  done < "$MANIFEST"

  mkdir -p "$TARGET_DIR"
  find "$TARGET_DIR" -mindepth 1 -delete
  (
    cd "$SNAPSHOT_DIR"
    find . -type f ! -name 'LOCK' ! -name 'manifest.sha256' | sort | while IFS= read -r rel; do
      rel="${rel#./}"
      mkdir -p "$TARGET_DIR/$(dirname "$rel")"
      cp -p "$rel" "$TARGET_DIR/$rel"
    done
  )
  echo "RESTORE_OK target=$TARGET_DIR files=$count"
  exit 0
fi

if [[ ! -d "$SOURCE_DIR" ]]; then
  echo "Source Pebble directory not found: $SOURCE_DIR" >&2
  exit 1
fi
if [[ "$RETENTION" -lt 1 ]]; then
  echo "Retention must be >= 1" >&2
  exit 1
fi

mkdir -p "$BACKUP_ROOT"
ts="$(date +%Y%m%d-%H%M%S)"
DEST_DIR="$BACKUP_ROOT/pebble-$ts"
idx=0
while [[ -e "$DEST_DIR" ]]; do
  idx=$((idx + 1))
  DEST_DIR="$BACKUP_ROOT/pebble-$ts-$idx"
done
mkdir -p "$DEST_DIR"

(
  cd "$SOURCE_DIR"
  find . -type f ! -name 'LOCK' ! -name 'manifest.sha256' | sort | while IFS= read -r rel; do
    rel="${rel#./}"
    mkdir -p "$DEST_DIR/$(dirname "$rel")"
    cp -p "$rel" "$DEST_DIR/$rel"
  done
)

: > "$DEST_DIR/manifest.sha256"
file_count=0
(
  cd "$DEST_DIR"
  find . -type f ! -name 'manifest.sha256' | sort | while IFS= read -r rel; do
    rel="${rel#./}"
    h="$(sha256_file "$rel")"
    printf '%s  %s\n' "$h" "$rel" >> "$DEST_DIR/manifest.sha256"
  done
)
file_count="$(wc -l < "$DEST_DIR/manifest.sha256" | tr -d ' ')"

mapfile -t snapshots < <(find "$BACKUP_ROOT" -maxdepth 1 -mindepth 1 -type d -name 'pebble-*' | sort -r)
if [[ "${#snapshots[@]}" -gt "$RETENTION" ]]; then
  for old in "${snapshots[@]:$RETENTION}"; do
    rm -rf "$old"
  done
fi

echo "BACKUP_OK snapshot=$DEST_DIR files=$file_count retention=$RETENTION"
