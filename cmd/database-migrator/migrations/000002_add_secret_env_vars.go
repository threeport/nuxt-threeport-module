package migrations

import (
	"context"
	"database/sql"

	goose "github.com/pressly/goose/v3"

	v0 "github.com/threeport/nuxt-threeport-module/pkg/api/v0"
)

func init() {
	goose.AddMigrationNoTxContext(Up000002, Down000002)
}

// Up000002 adds the SecretEnvVars column NuxtInstance gained after 000001
// first created the table.
//
// AddColumn, not AutoMigrate: AutoMigrate also reconciles every index and
// constraint on the table, and CockroachDB names the unique constraint on
// Name differently than GORM's migrator expects for a table it didn't
// create - the resulting "constraint ... does not exist" error crash-loops
// the init container. AddColumn is scoped to this one field and leaves the
// rest of the table alone, same as 000001 leaves every already-created
// table alone.
func Up000002(ctx context.Context, db *sql.DB) error {
	gormDb, err := getGormDbFromContext(ctx)
	if err != nil {
		return err
	}

	if gormDb.Migrator().HasColumn(&v0.NuxtInstance{}, "SecretEnvVars") {
		return nil
	}

	return gormDb.Migrator().AddColumn(&v0.NuxtInstance{}, "SecretEnvVars")
}

// Down000002 is a no-op. Goose has no ergonomic "drop column" primitive, and
// the column is nullable, so a rollback that simply stops writing to it needs
// nothing dropped.
func Down000002(ctx context.Context, db *sql.DB) error {
	return nil
}
