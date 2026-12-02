package core

// platformSettings are applied to every connection a store opens, after the common ones.
//
// On macOS a checkpoint syncs with F_FULLFSYNC: fsync(2) there hands the data to the drive but
// does not make the drive write its cache, and in WAL mode a checkpoint is the one moment a
// lost sync can damage the database. Apple's own SQLite, which the Swift version used, is built
// with this setting on (SQLITE_DEFAULT_CKPTFULLFSYNC); the pure-Go library is not.
const platformSettings = "PRAGMA checkpoint_fullfsync = ON;"
