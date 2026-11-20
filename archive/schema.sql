CREATE TABLE IF NOT EXISTS files (
	id INTEGER PRIMARY KEY,
	path TEXT UNIQUE NOT NULL, -- path in the archive --
	filename TEXT NOT NULL, -- original filename at the time of ingestion --
	mime_type TEXT NOT NULL, -- file's Mime type --
	size_bytes INTEGER NOT NULL, -- file size in bytes --
	archival_time TEXT NOT NULL, -- time of ingestion --
	sha256 TEXT NOT NULL -- sha256 checksum of the file --
);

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
	FOREIGN KEY (file_id) REFERENCES files(id) ON DELETE CASCADE,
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

CREATE INDEX IF NOT EXISTS idx_filename ON files(filename);
CREATE INDEX IF NOT EXISTS idx_filetype ON files(mime_type);
CREATE INDEX IF NOT EXISTS idx_filesize ON files(size_bytes);
CREATE INDEX IF NOT EXISTS idx_field_value ON tagged_file_fields(field_id, value);
CREATE INDEX IF NOT EXISTS idx_tag_name ON file_tags(tag_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_file_sha256 ON files(sha256);
