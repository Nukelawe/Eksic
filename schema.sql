CREATE TABLE IF NOT EXISTS files (
	id INTEGER PRIMARY KEY,
	path TEXT UNIQUE,
	name TEXT,
	type TEXT,
	timestamp TEXT
);

CREATE INDEX idx_filename ON files(name);
CREATE INDEX idx_filetype ON files(name);

CREATE TABLE IF NOT EXISTS tracks (
	track_id INTEGER PRIMARY KEY,
	title TEXT,
	composer TEXT,
	year INTEGER
);

CREATE TABLE IF NOT EXISTS track_versions (
	id INTEGER PRIMARY KEY,
	file_id INTEGER UNIQUE,
	track_id TEXT,
	name TEXT, -- often same as track title --
	year TEXT, -- the year this version was published --
	performer TEXT,
	conductor TEXT,
	duration REAL,
	description TEXT,
	FOREIGN KEY (track_id) REFERENCES tracks(track_id) ON DELETE CASCADE,
	FOREIGN KEY (file_id) REFERENCES files(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS tempos (
	tempo_id INTEGER PRIMARY KEY,
	track_version_id INTEGER,
	start_bpm REAL,
	end_bpm REAL,
	beat_count INTEGER, -- how many beats in this tempo constitutes a repeatable unit --
	FOREIGN KEY (track_version_id) REFERENCES track_versions(id) ON DELETE CASCADE
);

CREATE INDEX idx_tempos_bpm ON tempos(start_bpm, end_bpm);
