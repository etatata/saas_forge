package main

import (
	"context"
	"database/sql"
	"log"
	"os"
	"time"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/migrations"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required for explicit migration")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := database.Migrate(ctx, db, migrations.Files); err != nil {
		log.Fatalf("migration failed: %v", err)
	}
	log.Print("migrations applied")
}
