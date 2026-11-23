// Package permissions declares the fixed capabilities owned by this domain.
package permissions

const (
	OperationRead      = "operation.read"
	OperationConfigure = "operation.configure"
	FinanceConfigure   = "finance.configure"
)

func All() []string { return []string{OperationRead, OperationConfigure, FinanceConfigure} }
