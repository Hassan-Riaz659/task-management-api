// Package database owns the GORM/PostgreSQL connection lifecycle: opening
// the connection with the right pool settings, exposing a health check,
// and running auto-migrations in non-production environments. Nothing
// outside this package (and internal/repository, which receives the
// *gorm.DB via dependency injection) should import gorm or the postgres
// driver directly — that keeps the ORM an implementation detail of the
// persistence layer.
package database

import (
	"fmt"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/hassanterhana/task-management-api/internal/config"
	"github.com/hassanterhana/task-management-api/internal/models"
)

// Connect opens a PostgreSQL connection using GORM, configures the
// underlying connection pool, and verifies connectivity with a ping.
func Connect(cfg config.DatabaseConfig, logLevel gormlogger.LogLevel) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(cfg.DSN()), &gorm.Config{
		Logger: gormlogger.Default.LogMode(logLevel),
	})
	if err != nil {
		return nil, fmt.Errorf("database: failed to connect: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("database: failed to get underlying *sql.DB: %w", err)
	}

	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)

	if err := sqlDB.Ping(); err != nil {
		return nil, fmt.Errorf("database: failed to ping database: %w", err)
	}

	return db, nil
}

// AutoMigrate creates/updates tables from the GORM models. This is a
// convenience for local development; in staging/production, schema changes
// should go through the versioned SQL files in migrations/ (see
// migrations/README.md) applied with golang-migrate, so that every schema
// change is reviewed and reversible.
func AutoMigrate(db *gorm.DB) error {
	return db.AutoMigrate(
		&models.User{},
		&models.Task{},
	)
}

// Health checks whether the database connection is alive. It's used by the
// /health/ready endpoint so orchestrators (Docker/Kubernetes) can tell
// whether the service is actually ready to serve traffic.
func Health(db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Ping()
}
