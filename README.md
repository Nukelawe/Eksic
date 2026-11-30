# Eksic

Eksic is a Go CLI for building a long-term personal file archive. The goal is to
find a file by its metadata even when the drive holding it is offline, then open
it with ordinary tools once the drive is connected. That makes it possible to
consolidate files from old drives and import folders into one archive.

Eksic stores one copy of each distinct file as a regular file with a SHA-256 name.
SQLite holds the original filename and other metadata. A read-only snapshot of
the database can be kept online and queried while the archive drive is offline.
A restorable backup needs a consistent copy of both the database and the files.

SQL is the planned query interface. LLMs are the intended translation layer from
natural-language requests to SQL queries. The longer-term goal is to organize files by
custom metadata and let scripts assemble collections from the same archived copies.

## Related software

- TMSU adds tags and a mountable view to files in their existing locations.
  Eksic ingests the bytes so an import folder or old drive can be retired.
  [TMSU overview](https://tmsu.org/)
- TagStudio provides a graphical library for tagging and browsing existing
  folders. Eksic focuses on scripted ingestion into a deduplicated archive.
  [TagStudio libraries](https://docs.tagstud.io/libraries/)
- Perkeep inspired Eksic's focus on long-term preservation and deduplication.
  Perkeep models data as content-addressed blobs. Eksic keeps each archived file
  directly readable as a whole file, with metadata in SQLite.
  [Perkeep schema](https://perkeep.org/doc/schema/)

## Status

**Under active development.** The minimal usable version is documented in
[1.0 requirements](PRD.md) which is not yet satisfied.
