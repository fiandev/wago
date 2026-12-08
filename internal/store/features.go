package store

import "context"

// migrateFeatureTables runs additive DDL owned by feature files.
func (d *DB) migrateFeatureTables(ctx context.Context) error {
	if err := d.migrateChatStoreTables(ctx); err != nil {
		return err
	}
	return d.migrateLabelTables(ctx)
}
