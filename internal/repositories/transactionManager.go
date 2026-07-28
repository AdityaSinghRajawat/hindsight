package repositories

import (
	"context"
	"database/sql"
	"fmt"
)

// WithTransaction begins a transaction, runs fn, and commits on success. Any error from
// fn (or the commit) rolls the transaction back.
func (transactionManager *TransactionManager) WithTransaction(
	ctx context.Context,
	fn func(transaction *sql.Tx) error,
) error {
	transaction, err := transactionManager.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer transaction.Rollback()

	if err := fn(transaction); err != nil {
		return err
	}

	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}
