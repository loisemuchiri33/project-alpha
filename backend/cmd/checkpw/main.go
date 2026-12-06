package main

import (
	"context"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeni-lending/backend/internal/auth"
)

func main() {
	pw := "zenivision2030!"
	dsns := []string{
		"postgres://zeni:zeni_dev_only_change_me@127.0.0.1:5432/zeni?sslmode=disable",
		"postgres://zeni:zeni123@127.0.0.1:5432/zeni?sslmode=disable",
	}
	if u := os.Getenv("DATABASE_URL"); u != "" {
		dsns = []string{u}
	}

	var pool *pgxpool.Pool
	var err error
	for _, dsn := range dsns {
		pool, err = pgxpool.New(context.Background(), dsn)
		if err != nil {
			fmt.Println("try fail:", dsn[:40], err)
			continue
		}
		if err = pool.Ping(context.Background()); err != nil {
			fmt.Println("ping fail:", err)
			pool.Close()
			pool = nil
			continue
		}
		fmt.Println("connected OK")
		break
	}
	if pool == nil {
		fmt.Println("could not connect to DB")
		os.Exit(1)
	}
	defer pool.Close()

	var id, email, phone, role, hash string
	var active bool
	var deleted *string
	err = pool.QueryRow(context.Background(), `
		SELECT id::text, email, phone, role, is_active, password_hash,
		       deleted_at::text
		FROM users
		WHERE email = lower('ngugi4046@gmail.com') OR phone = '254700000001'
		ORDER BY role = 'superadmin' DESC
		LIMIT 1`).Scan(&id, &email, &phone, &role, &active, &hash, &deleted)
	if err != nil {
		fmt.Println("query user:", err)
		os.Exit(1)
	}
	fmt.Printf("user id=%s email=%s phone=%s role=%s active=%v deleted=%v\n", id, email, phone, role, active, deleted)
	fmt.Printf("hash len=%d start=%s\n", len(hash), hash[:min(24, len(hash))])

	h2, err := auth.HashPassword(pw)
	if err != nil {
		fmt.Println("hash:", err)
		os.Exit(1)
	}
	_, err = pool.Exec(context.Background(),
		`UPDATE users SET password_hash=$1, email='ngugi4046@gmail.com', is_active=true, role='superadmin', deleted_at=NULL
		 WHERE id=$2::uuid`, h2, id)
	if err != nil {
		fmt.Println("update:", err)
		os.Exit(1)
	}
	fmt.Println("password updated via pgx for", email)
	fmt.Println("Now: restart API if needed, then curl login")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
