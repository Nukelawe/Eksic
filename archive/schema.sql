CREATE TABLE IF NOT EXISTS archive_files (
	id INTEGER PRIMARY KEY,
	path TEXT UNIQUE NOT NULL, -- path in the archive --
	filename TEXT NOT NULL, -- original filename at the time of ingestion --
	mime_type TEXT NOT NULL, -- file's Mime type --
	size_bytes INTEGER NOT NULL CHECK (
		typeof(size_bytes) = 'integer' AND size_bytes >= 0
	),
	archival_time TEXT NOT NULL, -- time of ingestion --
	sha256 TEXT NOT NULL CHECK (
		typeof(sha256) = 'text'
		AND length(sha256) = 64
		AND instr(sha256, char(0)) = 0
		AND sha256 NOT GLOB '*[^0-9a-f]*'
	),
	state TEXT NOT NULL,
	staging_path TEXT UNIQUE, -- path in the archive --
	CHECK (
		(state = 'pending' AND staging_path IS NOT NULL AND staging_path <> '')
		OR (state = 'ready' AND staging_path IS NULL)
	)
);

CREATE VIEW IF NOT EXISTS files AS
SELECT id, path, filename, mime_type, size_bytes, archival_time, sha256
FROM archive_files
WHERE state = 'ready';

CREATE TABLE IF NOT EXISTS tags (
	id INTEGER PRIMARY KEY NOT NULL,
	name TEXT UNIQUE NOT NULL
);

CREATE TABLE IF NOT EXISTS fields (
	id INTEGER PRIMARY KEY NOT NULL,
	name TEXT UNIQUE NOT NULL
);

CREATE TABLE IF NOT EXISTS tag_fields (
	tag_id INTEGER NOT NULL,
	field_id INTEGER NOT NULL,
	PRIMARY KEY (tag_id, field_id),
	FOREIGN KEY (tag_id) REFERENCES tags(id) ON DELETE CASCADE,
	FOREIGN KEY (field_id) REFERENCES fields(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS file_tags (
	file_id INTEGER NOT NULL,
	tag_id INTEGER NOT NULL,
	PRIMARY KEY (file_id, tag_id),
	FOREIGN KEY (file_id) REFERENCES archive_files(id) ON DELETE CASCADE,
	FOREIGN KEY (tag_id) REFERENCES tags(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS tagged_file_fields (
	file_id INTEGER NOT NULL,
	tag_id INTEGER NOT NULL,
	field_id INTEGER NOT NULL,
	value TEXT NOT NULL,
	PRIMARY KEY (file_id, field_id),

	FOREIGN KEY (tag_id, field_id)
		REFERENCES tag_fields(tag_id, field_id) ON DELETE CASCADE,
	FOREIGN KEY (file_id, tag_id)
		REFERENCES file_tags(file_id, tag_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_filename ON archive_files(filename);
CREATE INDEX IF NOT EXISTS idx_filetype ON archive_files(mime_type);
CREATE INDEX IF NOT EXISTS idx_filesize ON archive_files(size_bytes);
CREATE INDEX IF NOT EXISTS idx_pending_archive_files ON archive_files(id)
WHERE state = 'pending';
CREATE INDEX IF NOT EXISTS idx_field_value ON tagged_file_fields(field_id, value);
CREATE INDEX IF NOT EXISTS idx_tag_name ON file_tags(tag_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_file_sha256 ON archive_files(sha256);
