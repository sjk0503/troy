package core

// The database schema. Open applies every migration whose number is above
// `PRAGMA user_version`, each inside one transaction, then sets `user_version`.
//
// Timestamps are INTEGER milliseconds since 1970. `tags` and `paths` are JSON arrays of strings.
//
// The texts below are frozen: they are byte for byte what Sources/TroyCore/Schema.swift
// produces, because files made by a release keep whatever the migration said then. A test pins
// their fingerprints. Change the schema by appending a migration, never by editing one.

// SchemaApplicationID is 'TROY' in ASCII. Written to `PRAGMA application_id` when the file is created.
const SchemaApplicationID int32 = 0x5452_4F59

// Applied in order. Index 0 is version 1.
var schemaMigrations = []string{schemaV1}

// SchemaMigrations returns the migrations, applied in order. Index 0 is version 1.
func SchemaMigrations() []string {
	return append([]string(nil), schemaMigrations...)
}

// SchemaCurrentVersion is the `user_version` this build writes and the highest it opens.
func SchemaCurrentVersion() int { return len(schemaMigrations) }

const schemaV1 = "" +
	"CREATE TABLE projects (\n" +
	"  id          INTEGER PRIMARY KEY AUTOINCREMENT,\n" +
	"  name        TEXT NOT NULL COLLATE NOCASE UNIQUE,\n" +
	"  summary     TEXT NOT NULL DEFAULT '',\n" +
	"  status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived')),\n" +
	"  created_at  INTEGER NOT NULL,\n" +
	"  updated_at  INTEGER NOT NULL\n" +
	") STRICT;\n" +
	"\n" +
	"CREATE TABLE project_paths (\n" +
	"  path        TEXT PRIMARY KEY,\n" +
	"  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE\n" +
	") STRICT, WITHOUT ROWID;\n" +
	"CREATE INDEX project_paths_project ON project_paths(project_id);\n" +
	"\n" +
	"CREATE TABLE records (\n" +
	"  id          INTEGER PRIMARY KEY AUTOINCREMENT,\n" +
	"  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,\n" +
	"  kind        TEXT NOT NULL CHECK (kind IN ('task','decision','note','result','prompt')),\n" +
	"  status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','doing','done','dropped')),\n" +
	"  title       TEXT NOT NULL,\n" +
	"  body        TEXT NOT NULL DEFAULT '',\n" +
	"  tags        TEXT NOT NULL DEFAULT '[]',\n" +
	"  paths       TEXT NOT NULL DEFAULT '[]',\n" +
	"  source      TEXT NOT NULL DEFAULT '',\n" +
	"  assignee    TEXT,\n" +
	"  claimed_at  INTEGER,\n" +
	"  rev         INTEGER NOT NULL DEFAULT 1,\n" +
	"  created_at  INTEGER NOT NULL,\n" +
	"  updated_at  INTEGER NOT NULL,\n" +
	"  updated_by  TEXT NOT NULL DEFAULT ''\n" +
	") STRICT;\n" +
	"CREATE INDEX records_project_updated ON records(project_id, updated_at DESC, id DESC);\n" +
	"CREATE INDEX records_project_kind_status ON records(project_id, kind, status);\n" +
	"CREATE INDEX records_doing ON records(project_id, claimed_at) WHERE status = 'doing';\n" +
	"\n" +
	"CREATE TABLE links (\n" +
	"  id          INTEGER PRIMARY KEY AUTOINCREMENT,\n" +
	"  source_id   INTEGER NOT NULL REFERENCES records(id) ON DELETE CASCADE,\n" +
	"  target_id   INTEGER NOT NULL REFERENCES records(id) ON DELETE CASCADE,\n" +
	"  relation    TEXT NOT NULL CHECK (relation IN ('part_of','depends_on','derived_from','supersedes','relates_to','conflicts_with')),\n" +
	"  note        TEXT NOT NULL DEFAULT '',\n" +
	"  created_by  TEXT NOT NULL DEFAULT '',\n" +
	"  created_at  INTEGER NOT NULL,\n" +
	"  CHECK (source_id <> target_id),\n" +
	"  CHECK (relation NOT IN ('relates_to','conflicts_with') OR source_id < target_id),\n" +
	"  UNIQUE (source_id, target_id, relation)\n" +
	") STRICT;\n" +
	"CREATE INDEX links_target ON links(target_id, relation);\n" +
	"\n" +
	"CREATE TABLE record_versions (\n" +
	"  id          INTEGER PRIMARY KEY AUTOINCREMENT,\n" +
	"  record_id   INTEGER NOT NULL REFERENCES records(id) ON DELETE CASCADE,\n" +
	"  rev         INTEGER NOT NULL,\n" +
	"  changed     TEXT NOT NULL,\n" +
	"  actor       TEXT NOT NULL DEFAULT '',\n" +
	"  created_at  INTEGER NOT NULL\n" +
	") STRICT;\n" +
	"CREATE INDEX record_versions_record ON record_versions(record_id, id DESC);\n" +
	"\n" +
	"-- Every change to a record leaves the previous values of the changed fields behind,\n" +
	"-- whoever writes it. json_patch drops the NULLs, so `changed` holds only what changed.\n" +
	"-- A takeover changes nothing but the holder, and is recorded as the previous holder.\n" +
	"CREATE TRIGGER records_version AFTER UPDATE OF title, body, kind, status, tags, paths, project_id, assignee ON records\n" +
	"WHEN old.title IS NOT new.title OR old.body IS NOT new.body OR old.kind IS NOT new.kind\n" +
	"  OR old.status IS NOT new.status OR old.tags IS NOT new.tags OR old.paths IS NOT new.paths\n" +
	"  OR old.project_id IS NOT new.project_id OR old.assignee IS NOT new.assignee\n" +
	"BEGIN\n" +
	"  INSERT INTO record_versions (record_id, rev, changed, actor, created_at)\n" +
	"  VALUES (old.id, old.rev, json_patch('{}', json_object(\n" +
	"    'title',     CASE WHEN old.title IS NOT new.title THEN old.title END,\n" +
	"    'body',      CASE WHEN old.body IS NOT new.body THEN old.body END,\n" +
	"    'kind',      CASE WHEN old.kind IS NOT new.kind THEN old.kind END,\n" +
	"    'status',    CASE WHEN old.status IS NOT new.status THEN old.status END,\n" +
	"    'tags',      CASE WHEN old.tags IS NOT new.tags THEN json(old.tags) END,\n" +
	"    'paths',     CASE WHEN old.paths IS NOT new.paths THEN json(old.paths) END,\n" +
	"    'projectID', CASE WHEN old.project_id IS NOT new.project_id THEN old.project_id END,\n" +
	"    'assignee',  CASE WHEN old.assignee IS NOT new.assignee THEN old.assignee END\n" +
	"  )), new.updated_by, new.updated_at);\n" +
	"  DELETE FROM record_versions\n" +
	"  WHERE record_id = old.id\n" +
	"    AND id NOT IN (SELECT id FROM record_versions WHERE record_id = old.id ORDER BY id DESC LIMIT 50);\n" +
	"END;"

// SchemaSearchIndex is the full-text index over title, tags and body. Created after the
// migrations, and only when this SQLite build has FTS5 with the trigram tokenizer; otherwise
// search falls back to LIKE. Trigram matches any substring of three or more characters, which
// also covers Korean compounds and camelCase identifiers. Shorter terms are matched with LIKE.
const SchemaSearchIndex = "" +
	"CREATE VIRTUAL TABLE IF NOT EXISTS records_fts USING fts5(\n" +
	"  title, tags, body, content='records', content_rowid='id', tokenize='trigram'\n" +
	");\n" +
	"CREATE TRIGGER IF NOT EXISTS records_fts_insert AFTER INSERT ON records BEGIN\n" +
	"  INSERT INTO records_fts (rowid, title, tags, body) VALUES (new.id, new.title, new.tags, new.body);\n" +
	"END;\n" +
	"CREATE TRIGGER IF NOT EXISTS records_fts_delete AFTER DELETE ON records BEGIN\n" +
	"  INSERT INTO records_fts (records_fts, rowid, title, tags, body) VALUES ('delete', old.id, old.title, old.tags, old.body);\n" +
	"END;\n" +
	"CREATE TRIGGER IF NOT EXISTS records_fts_update AFTER UPDATE OF title, tags, body ON records BEGIN\n" +
	"  INSERT INTO records_fts (records_fts, rowid, title, tags, body) VALUES ('delete', old.id, old.title, old.tags, old.body);\n" +
	"  INSERT INTO records_fts (rowid, title, tags, body) VALUES (new.id, new.title, new.tags, new.body);\n" +
	"END;"
