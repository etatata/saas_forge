package main

import (
	"context"
	"database/sql"
	"log"
	"os"
	"time"

	"saasforge.local/backend/internal/database"
	saasforgemigrations "saasforge.local/backend/migrations-saasforge"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required for SaaSForge migration")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := database.Migrate(ctx, db, saasforgemigrations.Files); err != nil {
		log.Fatalf("SaaSForge migration failed: %v", err)
	}
	log.Print("SaaSForge migrations applied")
}
