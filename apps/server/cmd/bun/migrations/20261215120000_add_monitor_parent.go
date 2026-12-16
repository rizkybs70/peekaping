package migrations

import (
	"context"
	"database/sql"
	"errors"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
)

// Gives a monitor a parent: the group it belongs to. A monitor with a parent is one of the group's
// members, and a group's status is what its members add up to (see the monitor module's rollup).
//
// The column is nullable and carries no foreign key on purpose. A parent is one row of the same
// table, so a key would be self-referential, and SQLite cannot drop a column that carries a key:
// the down migration would have to rebuild monitors instead of dropping a column. Referential
// integrity is kept by the monitor service instead: a create or an update only accepts a parent
// that exists, is a group, and is in the same workspace, and deleting a group frees its members
// (their parent_id goes back to NULL) rather than deleting them or leaving them pointing at
// nothing.
//
// An install that already has monitors keeps every one of them without a parent: every monitor is
// its own top-level monitor until an update says otherwise, which is what the monitors of an
// install that predates groups are.

func init() {
	Migrations.MustRegister(addMonitorParent, dropMonitorParent)
}

const (
	parentColumn = "parent_id"
	monitorsName = "monitors"
)

func parentIndexName() string { return "idx_" + monitorsName + "_" + parentColumn }

func addMonitorParent(ctx context.Context, db *bun.DB) error {
	if db.Dialect().Name() == dialect.SQLite {
		return addMonitorParentSQLite(ctx, db)
	}
	return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		has, err := hasParentColumn(ctx, tx)
		if err != nil || has {
			return err
		}
		if _, err := tx.ExecContext(ctx, "ALTER TABLE ? ADD COLUMN ? UUID", bun.Ident(monitorsName), bun.Ident(parentColumn)); err != nil {
			return err
		}
		return createParentIndex(ctx, tx)
	})
}

func addMonitorParentSQLite(ctx context.Context, db *bun.DB) (err error) {
	conn, restore, err := foreignKeysOff(ctx, db)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, restore()) }()

	return conn.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		has, err := hasParentColumn(ctx, tx)
		if err != nil || has {
			return err
		}
		if _, err := tx.ExecContext(ctx, "ALTER TABLE ? ADD COLUMN ? UUID", bun.Ident(monitorsName), bun.Ident(parentColumn)); err != nil {
			return err
		}
		return createParentIndex(ctx, tx)
	})
}

// dropMonitorParent is the way back: the members of a group are kept and become top-level
// monitors, and the column and its index go.
func dropMonitorParent(ctx context.Context, db *bun.DB) error {
	if db.Dialect().Name() == dialect.SQLite {
		return dropMonitorParentSQLite(ctx, db)
	}
	return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		has, err := hasParentColumn(ctx, tx)
		if err != nil || !has {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DROP INDEX IF EXISTS ?", bun.Ident(parentIndexName())); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "ALTER TABLE ? DROP COLUMN ?", bun.Ident(monitorsName), bun.Ident(parentColumn))
		return err
	})
}

func dropMonitorParentSQLite(ctx context.Context, db *bun.DB) (err error) {
	conn, restore, err := foreignKeysOff(ctx, db)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, restore()) }()

	return conn.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		has, err := hasParentColumn(ctx, tx)
		if err != nil || !has {
			return err
		}
		// SQLite refuses to drop a column an index names, so the index goes first
		if _, err := tx.ExecContext(ctx, "DROP INDEX IF EXISTS ?", bun.Ident(parentIndexName())); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "ALTER TABLE ? DROP COLUMN ?", bun.Ident(monitorsName), bun.Ident(parentColumn))
		return err
	})
}

func hasParentColumn(ctx context.Context, q bun.IDB) (bool, error) {
	var count int
	var err error
	if q.Dialect().Name() == dialect.SQLite {
		err = q.NewRaw("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?", monitorsName, parentColumn).Scan(ctx, &count)
	} else {
		err = q.NewRaw("SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?", monitorsName, parentColumn).Scan(ctx, &count)
	}
	if err != nil && errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return count > 0, err
}

func createParentIndex(ctx context.Context, tx bun.Tx) error {
	_, err := tx.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS ? ON ? (?)", bun.Ident(parentIndexName()), bun.Ident(monitorsName), bun.Ident(parentColumn))
	return err
}
