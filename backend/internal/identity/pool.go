package identity

import (
	"errors"
	"os"
	"strconv"
)

// All processes read the same budget; deployment must count every replica.
func poolLimit(role string) (int, error) {
	values := map[string]int{"MERCHANT_DB_MAX_OPEN_CONNS": 10, "ADMIN_DB_MAX_OPEN_CONNS": 5, "WORKER_DB_MAX_OPEN_CONNS": 5, "DB_RESERVED_CONNECTIONS": 5, "DB_CONNECTION_BUDGET": 30}
	for key, fallback := range values {
		raw := os.Getenv(key)
		if raw == "" {
			values[key] = fallback
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 10000 {
			return 0, errors.New("invalid " + key)
		}
		values[key] = n
	}
	if values["DB_RESERVED_CONNECTIONS"] < 2 || values["MERCHANT_DB_MAX_OPEN_CONNS"]+values["ADMIN_DB_MAX_OPEN_CONNS"]+values["WORKER_DB_MAX_OPEN_CONNS"]+values["DB_RESERVED_CONNECTIONS"] > values["DB_CONNECTION_BUDGET"] {
		return 0, errors.New("database connection budget exceeded or insufficient maintenance reserve")
	}
	switch role {
	case "merchant":
		return values["MERCHANT_DB_MAX_OPEN_CONNS"], nil
	case "admin":
		return values["ADMIN_DB_MAX_OPEN_CONNS"], nil
	case "worker":
		return values["WORKER_DB_MAX_OPEN_CONNS"], nil
	case "command":
		return 2, nil
	default:
		return 0, errors.New("invalid database process role")
	}
}

// PoolLimit is consumed by the process bootstrap package.
func PoolLimit(role string) (int, error) { return poolLimit(role) }
