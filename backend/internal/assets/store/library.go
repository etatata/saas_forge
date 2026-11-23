package assetsstore

import (
	"database/sql"
	"time"

	"dianying.local/backend/internal/assets"
	systemlibrarystore "dianying.local/backend/internal/assets/store/systemlibrary"
	"dianying.local/backend/internal/database"
)

func NewSystemLibrary(db *sql.DB, store assets.ObjectStore, validator assets.Validator, operator string, now func() time.Time, auth systemlibrarystore.AdminTxRunner) *assets.SystemLibrary {
	return assets.NewSystemLibrary(assets.SystemLibraryConfig{Transactions: systemlibrarystore.Transactions(database.NewTxPort(db)), AdminTransactions: systemlibrarystore.AdminTransactions(auth), Store: store, Validator: validator, Operator: operator, Now: now})
}
func OpenSystemLibraryFromEnv(tx systemlibrarystore.TxRunner, auth systemlibrarystore.AdminTxRunner, operator string) (*assets.SystemLibrary, error) {
	return assets.OpenSystemLibraryFromEnv(systemlibrarystore.Transactions(tx), systemlibrarystore.AdminTransactions(auth), operator)
}
