# Catalogue 1.0 product requirements

Catalogue is a command-line tool for archiving files, deduplicating their contents,
and finding them through SQL. After successful ingestion, the user can delete the
original and rely on the archive as the sole working copy. The user configures
regular, automatic backups with an external utility.

## Archive and ingestion

- `init` initializes a new archive in an existing directory. Version 1.0 starts with
  newly initialized archives. Migration is outside this release.
- `ingest` accepts one file per invocation. Collection-specific scripts select files
  and invoke `ingest`. SQLite stores metadata only. Archived bytes remain directly
  accessible at dated, SHA-256-addressed paths within the archive.
- Each ready record contains the original filename, archive-relative path, archival
  time, MIME type, byte size, and SHA-256 checksum.
- A size and checksum match triggers a byte comparison. Identical bytes reuse the
  existing file and record across ingestion dates. If the archived file is missing,
  unreadable, or differs in content, ingestion fails and preserves the original.

## Crash consistency and recovery

- Every published file has a committed metadata record, either pending or ready.
  Every ready record points to a durable archived file. Both guarantees hold after
  an interruption, including when the database is opened directly with SQLite.
- Stage and verify the file on disk. Before publication, durably commit a pending
  record with the paths and metadata needed for recovery. Make the published bytes
  and their directory entries durable before committing the ready state. Report
  successful archiving only after that commit is durable.
- Commands that open an existing archive, including `search`, automatically attempt
  recovery. Verify a pending record's published file before marking it ready. If
  only a valid staged copy exists, finish publishing it. If both copies are absent,
  discard the pending record. Recovery works across ingestion dates and without the
  original. Handle abandoned staging files left by interruptions.
- If recovery finds a file that fails verification, preserve the file and its record
  and report the affected path. If recovery cannot restore consistency, block
  archive writes and allow read-only access to ready records, with a warning on
  stderr.

## Actions on the original

Choose at most one action. Apply it only after a durable archive copy is confirmed,
including when ingestion reuses a verified duplicate.

| Flag | Behavior |
| --- | --- |
| `--keep` | Leave the original in place. This is the default. |
| `--delete` | Remove the original. |
| `--symlink` | Replace the original with a symlink to the absolute archived path. |
| `--move <destination>` | Rename on the same filesystem. Refuse to overwrite. |

Reject `--metadata` before ingestion with an error stating that it is unsupported.

When archiving succeeds, stdout contains a JSON result with the archive-relative
`path` and a `duplicate` boolean. An archiving failure exits nonzero with empty
stdout. If archiving succeeds and the action on the original fails, emit the same
JSON result, describe the action failure on stderr, and exit nonzero.

## Search and verification

- `search` accepts one read-only SQL query over the documented `files` interface,
  which exposes ready records. Its paths are archive-relative, as in ingestion
  results. Archive opening can write during automatic recovery.
- Emit one JSON object per result row, with SQL column names or aliases as keys.
  Require unique output column names. Zero matches produce empty stdout and a
  successful exit.
- `verify` scans for unregistered files, missing files, and checksum mismatches.
  Use it after restoring a backup or when external changes are suspected. Routine
  commands recover pending ingestions without scanning the whole archive.

## Backup and restore

The backup covers the entire archive directory, including SQLite and stored files.
The user can use incremental backups from a consistent storage snapshot or pause
archive writes for the duration of the backup. During that pause, stop commands
that can write through automatic recovery, including `search`. The user supplies,
configures, and schedules the backup utility.

## Release acceptance

- Document initialization, ingestion and its source actions, example SQL queries,
  and backup and restore procedures.
- Exercise the built CLI in a temporary archive. Check initialization, ingestion,
  duplicate reuse, source actions, search, verification, and invalid inputs. Check
  exit statuses, stdout and stderr, metadata, stored bytes, and the original.
- Test interruptions around publication and database commits. Confirm that recovery
  preserves the archive guarantees and falls back to read-only access when needed.
- Trial a small real collection. Repeat ingestion to confirm reuse, find and open
  files from SQL results, then restore a backup and verify the restored archive.
