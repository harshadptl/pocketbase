package core

import "errors"

// ErrPostgresBackupUnsupported prevents creating misleading filesystem-only backups.
var ErrPostgresBackupUnsupported = errors.New("built-in ZIP backup/restore is unavailable with PostgreSQL; use pg_dump/pg_restore and back up file storage separately")

// CreateBackup invokes backup hooks. The PostgreSQL backend requires an external
// database and file-storage backup strategy; the default action fails explicitly.
func (app *BaseApp) CreateBackup(name string) error {
	event := &BackupEvent{App: app, Name: name}
	return app.OnBackupCreate().Trigger(event, func(e *BackupEvent) error { return ErrPostgresBackupUnsupported })
}
