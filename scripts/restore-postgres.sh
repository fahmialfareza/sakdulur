#!/usr/bin/env bash

set -euo pipefail

# --revoke-sessions signs everyone out and voids emailed links after the restore. Use it for production: the dump
# predates later sign-outs, password changes and removed members, which a restore would otherwise bring back.
revoke_sessions=false
if [[ "${1:-}" == "--revoke-sessions" ]]; then
  revoke_sessions=true
  shift
fi

if [[ $# -lt 1 ]]; then
  echo "Usage: $0 [--revoke-sessions] <backup-file-path>" >&2
  exit 1
fi

backup_file="$1"

if [[ ! -f "${backup_file}" ]]; then
  echo "Backup file not found: ${backup_file}" >&2
  exit 1
fi

if [[ -z "${RESTORE_DATABASE_URL:-}" ]]; then
  echo "RESTORE_DATABASE_URL is required." >&2
  exit 1
fi

if ! command -v pg_restore >/dev/null 2>&1 || { "${revoke_sessions}" && ! command -v psql >/dev/null 2>&1; }; then
  echo "pg_restore (and psql for --revoke-sessions) is required. Install the PostgreSQL client tools first." >&2
  exit 1
fi

# Never echo credentials: show the target without the password.
echo "Backup file: ${backup_file}"
echo "Restore target: $(sed -E 's#://([^:/@]+):[^@]*@#://\1:***@#' <<< "${RESTORE_DATABASE_URL}")"
echo "Existing family-tree tables in the target will be dropped and recreated."
read -r -p "Type 'restore' to continue: " confirmation

if [[ "${confirmation}" != "restore" ]]; then
  echo "Restore cancelled."
  exit 1
fi

pg_restore --dbname="${RESTORE_DATABASE_URL}" --clean --if-exists --no-owner --no-privileges --single-transaction "${backup_file}"

if "${revoke_sessions}"; then
  psql "${RESTORE_DATABASE_URL}" -v ON_ERROR_STOP=1 -q -c \
    "BEGIN; UPDATE sessions SET revoked_at = now() WHERE revoked_at IS NULL; UPDATE auth_tokens SET used_at = now() WHERE used_at IS NULL; COMMIT;"
  echo "All sessions were revoked and unused emailed links voided: everyone signs in again."
  echo "Re-apply member removals, password resets and erasure requests made after the dump."
else
  echo "Sessions in the dump are still valid. For a production restore, rerun with --revoke-sessions."
fi

echo "Restore completed."
