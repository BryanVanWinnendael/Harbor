package db

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/crypto/bcrypt"
)

type Store struct {
	Db *sql.DB
}

func NewStore(dbName string) (Store, error) {
	Db, err := getConnection(dbName)
	if err != nil {
		return Store{}, err
	}

	if err := createMigrations(Db); err != nil {
		return Store{}, err
	}

	return Store{
		Db,
	}, nil
}

func getConnection(dbName string) (*sql.DB, error) {
	var (
		err error
		db  *sql.DB
	)

	dataDir := "./data"
	if err := os.MkdirAll(dataDir, os.ModePerm); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %w", err)
	}

	dbPath := filepath.Join(dataDir, dbName)

	db, err = sql.Open("sqlite3", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to the database: %w", err)
	}

	log.Println("Connected Successfully to the Database at", dbPath)

	return db, nil
}

func createMigrations(db *sql.DB) error {
	stmt := `CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		password VARCHAR(255) NOT NULL,
		username VARCHAR(64) NOT NULL UNIQUE,
		changed_password BOOLEAN DEFAULT FALSE
	);`

	_, err := db.Exec(stmt)
	if err != nil {
		return err
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS alert_settings (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		enabled BOOLEAN NOT NULL DEFAULT FALSE,
		recipient TEXT NOT NULL DEFAULT '',
		host TEXT NOT NULL DEFAULT '',
		port TEXT NOT NULL DEFAULT '587',
		username TEXT NOT NULL DEFAULT '',
		password TEXT NOT NULL DEFAULT ''
	);
	INSERT OR IGNORE INTO alert_settings (id) VALUES (1);`)
	if err != nil {
		return err
	}

	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS usage_history (
		time INTEGER NOT NULL,
		container TEXT NOT NULL,
		cpu REAL NOT NULL,
		memory REAL NOT NULL,
		PRIMARY KEY (container, time)
	) WITHOUT ROWID;
	CREATE INDEX IF NOT EXISTS usage_history_time ON usage_history (time);
	CREATE TABLE IF NOT EXISTS program_usage (
		time INTEGER NOT NULL,
		container TEXT NOT NULL,
		name TEXT NOT NULL,
		cpu REAL NOT NULL,
		PRIMARY KEY (time, container, name)
	) WITHOUT ROWID;`)
	if err != nil {
		return err
	}

	// Added later, so databases from before need them too
	for _, column := range []string{
		"usage_history ADD COLUMN memory_bytes REAL",
		"usage_history ADD COLUMN network REAL",
		"usage_history ADD COLUMN disk REAL",
		"alert_settings ADD COLUMN spikes BOOLEAN NOT NULL DEFAULT FALSE",
	} {
		_, err = db.Exec("ALTER TABLE " + column)
		if err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			return err
		}
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte("admin"), 8)
	if err != nil {
		return err
	}

	stmt = `INSERT INTO users(id, password, username, changed_password) VALUES($1, $2, $3, $4)`

	db.Exec(
		stmt,
		"1",
		string(hashedPassword),
		"admin",
		false,
	)

	return nil
}
