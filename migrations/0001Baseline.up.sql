CREATE TABLE folders (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    path TEXT NOT NULL UNIQUE,
    enabled INTEGER NOT NULL DEFAULT 1,
    last_scanned_at INTEGER NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER NULL
);

CREATE TABLE files (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    folder_id INTEGER NOT NULL REFERENCES folders(id) ON DELETE RESTRICT,
    path TEXT NOT NULL UNIQUE,
    content_hash TEXT NULL,
    size_bytes INTEGER NOT NULL,
    mime_type TEXT NOT NULL,
    fs_mtime INTEGER NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('PENDING','EXTRACTING','INDEXED','PARTIAL','FAILED','MISSING')),
    error TEXT NULL,
    extractor TEXT NULL,
    text_len INTEGER NOT NULL DEFAULT 0,
    thumbnail_path TEXT NULL,
    indexed_at INTEGER NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER NULL
);

CREATE INDEX idx_files_folder_id ON files(folder_id);
CREATE INDEX idx_files_status ON files(status);
CREATE INDEX idx_files_hash ON files(content_hash);
CREATE INDEX idx_files_mtime ON files(fs_mtime);
CREATE INDEX idx_files_live ON files(path) WHERE deleted_at IS NULL;

CREATE TABLE chunks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    file_id INTEGER NOT NULL REFERENCES files(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL,
    text TEXT NOT NULL,
    char_start INTEGER NOT NULL,
    char_end INTEGER NOT NULL,
    embedded INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER NULL,
    UNIQUE (file_id, seq)
);

CREATE INDEX idx_chunks_file_id ON chunks(file_id);
CREATE INDEX idx_chunks_embedded ON chunks(embedded);

CREATE TABLE queue_jobs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL CHECK (kind IN ('EXTRACT','EMBED','REMOVE','RESCAN_FOLDER')),
    file_path TEXT NOT NULL,
    file_id INTEGER NULL REFERENCES files(id) ON DELETE SET NULL,
    status TEXT NOT NULL DEFAULT 'READY' CHECK (status IN ('READY','CLAIMED','DONE','FAILED')),
    attempts INTEGER NOT NULL DEFAULT 0,
    run_after INTEGER NOT NULL DEFAULT 0,
    claimed_by TEXT NULL,
    last_error TEXT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER NULL
);

CREATE INDEX idx_queue_ready ON queue_jobs(status, run_after);
CREATE INDEX idx_queue_path ON queue_jobs(file_path);

CREATE TABLE settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER NULL
);

CREATE TABLE search_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    query TEXT NOT NULL,
    result_count INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER NULL
);
