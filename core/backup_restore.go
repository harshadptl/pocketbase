package core

// RestoreBackup invokes restore hooks. Stop the app and use pg_restore together
// with a matching file-storage backup instead of restoring SQLite ZIP archives.
func (app *BaseApp) RestoreBackup(name string) error {
	event := &BackupEvent{App: app, Name: name}
	return app.OnBackupRestore().Trigger(event, func(e *BackupEvent) error { return ErrPostgresBackupUnsupported })
}
