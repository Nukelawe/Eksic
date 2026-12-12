# Eksic 1.0 product requirements

Eksic is a command-line tool for archiving files, deduplicating their contents,
and finding them through SQL. After successful ingestion, the user can delete the
original and rely on the archive as the sole working copy. The user configures
regular, automatic backups with an external utility.

## Archive layout and guarantees

- An archive comprises a SQLite catalogue and its registered storage locations.
  The global `--archive <directory>` selects the local archive directory, which
  contains the catalogue and exposes the storage locations available on that host.
- One file identity holds the SHA-256 checksum and byte size. Each location can
  hold one copy of that file. A copy records its location, location-relative path,
  original filename, MIME type, and ingestion time. Copies remain directly
  accessible at dated, SHA-256-addressed paths within their locations.
- Every published copy has a committed record, either ready or pending ingestion
  or deletion. Every ready copy points to durable bytes on its registered
  location. These guarantees hold after an interruption, including when the
  catalogue is opened directly with SQLite. A location can be offline.
- URL-only entries are outside 1.0. A future library entry can carry a URL without
  a checksum independently of the records for durable copies.

## Storage selection

- Each location has a generated, stable ID and a name unique within the archive.
  Its entry in the archive directory is an ID-named directory or a symlink to an
  ID-named directory. For removable storage, put the target directory inside the
  mounted filesystem. The mount point can have a descriptive name.
- A visible `eksic-location` file inside each location records the archive ID and
  location ID. Before touching stored files, check both IDs against the catalogue.
  An absent directory or dangling symlink means the location is offline. A present
  directory with a missing or mismatched identity file is unusable. Report these
  cases separately.
- `ingest`, `delete`, `verify`, and `recover` select a location by name with
  `--storage <name>`. If exactly one location is registered, infer it when the
  flag is omitted. Otherwise require explicit selection and exit nonzero without
  prompting. Host-specific defaults are outside 1.0.

## Pending operations

`search`, `ingest`, `delete`, and location-management commands accept
`--pending=ignore|warn|block` for pending ingests and deletions across the
catalogue. The default is `warn`. With pending records, `ignore` continues
silently, `warn` reports them on stderr and continues, and `block` exits nonzero
before querying, prompting, or changing the archive.
If a pending record reserves the requested checksum, `ingest` and `delete` fail
and direct the user to `recover` under every policy.

## `init`

- `init` creates an archive ID and a catalogue in an existing archive directory.
  Register storage separately. Version 1.0 starts with newly initialized archives.
  Migration is outside this release.

## `add-location`

- Register a unique location name, generate its ID, and create its directory and
  identity file. For external storage, create the ID-named directory beneath the
  supplied parent and link to it from the archive directory. Report the resulting
  path. Other hosts can attach that location by creating their own symlink.
- Allow retries to complete an identifiable interrupted registration. Preserve
  existing files and diagnose conflicting directories or links.

## `rename-location`

Change a location's name in the catalogue. Require the new name to be unique.
The location may be offline. Its ID, paths, and symlinks remain valid.

## `unregister-location`

Remove a location from the catalogue only when it has zero copies and zero
pending operations. The operator removes the directory or symlink separately.

## `ingest`

- `ingest` accepts one source file per invocation. Collection-specific scripts
  select files and invoke `ingest`.
- Ordinary ingestion checks for duplicates across the catalogue. Reuse an existing
  copy in the selected location after byte comparison. If it is missing, unreadable,
  or differs in content, fail and preserve the source. If the matching checksum and
  size occur only in other locations, report those locations, exit nonzero, and
  preserve the source.
- `--replicate` requires a matching checksum and size with at least one ready copy
  in the catalogue. Reuse a verified local copy or store and verify a local copy
  from the supplied source. If there is no match, fail and preserve the source.
- Stage and verify the file on disk. Before publication, durably commit a pending
  record with the paths and metadata needed for recovery. Make the published bytes
  and their directory entries durable before committing the ready state. Report
  successful archiving only after that commit is durable.

### Actions on the original

Choose at most one action. Apply it only after confirming a durable copy in the
selected location, including when ingestion reuses a verified duplicate.

| Flag | Behavior |
| --- | --- |
| `--keep` | Leave the original in place. This is the default. |
| `--delete` | Remove the original. |
| `--symlink` | Replace the original with a symlink to the absolute archived path. |
| `--move <destination>` | Rename on the same filesystem. Refuse to overwrite. |

Reject `--metadata` before ingestion with an error stating that it is unsupported.

When archiving succeeds, stdout contains a JSON result with `location_id`, the
location-relative `path`, and a `duplicate` boolean. Set `duplicate` to true only
when reusing a verified copy in the selected location. An archiving failure exits
nonzero with empty stdout. If archiving succeeds and the action on the original
fails, emit the same JSON result, describe the action failure on stderr, and exit
nonzero.

## `search`

- `search` needs only the catalogue and accepts one read-only SQL query. The
  documented `files` view returns one row per ready copy, including copies at
  offline locations. Expose the shared file ID, location ID and name,
  location-relative path, original filename, ingestion time, MIME type, checksum,
  and size. Queries can also read other tables and views, including pending records.
- Emit one JSON object per result row, with SQL column names or aliases as keys.
  Require unique output column names. Zero matches produce empty stdout and a
  successful exit.

## `delete`

- `delete` accepts one full SHA-256 checksum and removes its copy in the selected
  location. If no copy matches there, exit nonzero. When the last copy is removed,
  remove the file identity. Eksic keeps no trash or deletion history. A later
  ingest of identical bytes then starts fresh.
- Unless `--yes` is supplied, show the location, filename, location-relative path,
  size, full checksum, and other catalogued locations on stderr. Indicate when this
  is the last copy. Obtain affirmative confirmation on an interactive terminal
  before hashing or recording the deletion. If the copy is replaced while
  confirmation is pending, require a fresh confirmation.
- Before accepting deletion, require an existing regular file that matches the
  recorded size and checksum. `--skip-checksum` skips hashing and retains the
  other checks. If a check fails, exit nonzero and preserve the archive state.
- Durably commit the pending deletion before removing the file. At that commit,
  hide that copy from `files` and reserve its checksum until deletion completes.
  Make the file removal durable before committing removal of its record.
- On success, emit one JSON object on stdout with `location_id` and the
  location-relative `path`.
  Cancellation and failure exit nonzero with empty stdout and a diagnostic on
  stderr. If deletion was durably accepted and remains pending, direct the user
  to `recover`.
- External symlinks may dangle after deletion. Offline catalogue snapshots show
  the old entry until refreshed. Their owners manage both.

## Maintenance

### `verify`

- `verify` is read-only. Report pending ingests and deletions across the
  catalogue with their locations. Check only the selected location for orphaned
  files, abandoned staging files, missing ready copies, and checksum mismatches.
  A pending deletion can have its file present or absent. Use `verify` after
  restoring a backup or when external changes are suspected.

### `recover`

- Resolve pending operations in the selected location. Report pending work at
  other locations with their names.
- To recover a pending ingest, verify the published copy before
  marking its record ready. If only a valid staged copy exists, publish it. If
  both copies are absent, discard the pending record. Recovery works across
  ingestion dates and without the original.
- If a copy fails verification, stop recovery, preserve the copies and the
  pending record, and report the affected path.
- `recover` completes a pending deletion when the file is absent or passes the
  regular-file, size, and checksum checks. `recover --skip-deletion-checksum`
  skips hashing for pending deletions in the selected location. Recovery chooses
  its own checks each time and always fully verifies copies for pending ingests.
- On a verification conflict, `recover` preserves the file and pending record
  and reports the affected path. Move a conflicting file to a safe location
  outside the archive, then rerun `recover` to clear the pending deletion.

## Catalogue sharing and writer handoff

Only one host writes to an archive at a time. Before handing off, resolve pending
work across all locations, stop writes, and publish a consistent catalogue
snapshot to a shared destination. The next writer starts from that snapshot.
Other hosts can search their local snapshots while disconnected. Publication
uses external tools and each host maintains its own storage links.

To replicate a set of files, query the catalogue for ready source copies and
retain their paths, filenames, and checksums. Transfer the selected files into
staging outside managed storage with a tool such as `rsync` or `scp`. Restore
the original filenames in staging if they should be recorded on the new copies.
After the writer handoff, run `ingest --replicate` for each input at the
destination. Confirm the new copies in the catalogue and publish the update.

## Backup and restore

A full recovery point includes a consistent catalogue snapshot and a matching
backup of every location, including its identity file. Pause archive writes
while capturing the set, or use coordinated storage snapshots. Backup jobs can
run separately and reuse a prior backup of an unchanged location. Record which
versions form the set. Restore the matching versions, recreate host-local
storage links as needed, and run `verify` for each restored location.

The user supplies, configures, and schedules the backup utility. Its retention
and sync policies determine when deletions propagate and whether older copies
remain restorable.

## Release acceptance

- Document initialization, location management, ingestion and source actions,
  replication, deletion, maintenance, SQL queries, writer handoff, and restore.
- Exercise the built CLI with two locations. Check offline search, location
  selection, identity mismatches, duplicate reuse, replication, location
  management, source actions, and invalid inputs. Check exit statuses, stdout
  and stderr, metadata, stored bytes, and the original.
- Test interruptions around publication, removal, and database commits. Confirm
  that `recover` preserves the archive guarantees, that `verify` reports pending
  work without changing the archive, and that commands with `--pending` honor
  each policy.
- Exercise deletion confirmation, stale selections, both checksum bypass flags,
  recovery conflicts, and fresh ingestion of deleted content.
- Trial a small real collection across two hosts. Publish and hand off the
  catalogue, replicate selected files, find and open them from SQL results, then
  restore a full recovery point and verify both locations.
