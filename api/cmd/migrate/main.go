// Command migrate prepares the database: up, down, seed (demo data) and admin (first real administrator).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/thronejuice/cmms-portfolio/api/internal/repo"
	"github.com/thronejuice/cmms-portfolio/api/internal/seed"
	"github.com/thronejuice/cmms-portfolio/api/internal/service"
	"github.com/thronejuice/cmms-portfolio/api/migrations"
)

const usage = `usage: migrate up | down | seed | admin <employee-code> <name>
  up     apply all migrations
  down   revert the latest migration
  seed   add the fictional demo plant and users to an empty database (needs SEED_PASSWORD)
  admin  create an administrator and print a one-time password`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	url := os.Getenv("DATABASE_URL")
	if len(args) == 0 {
		return errors.New(usage)
	}
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	switch {
	case args[0] == "up" && len(args) == 1:
		return migrations.Up(url)
	case args[0] == "down" && len(args) == 1:
		return migrations.Down(url)
	case args[0] == "seed" && len(args) == 1, args[0] == "admin" && len(args) == 3:
	default:
		return errors.New(usage)
	}
	store, err := repo.Open(url)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	svc := service.New(store, nil, time.Hour)
	if args[0] == "seed" {
		added, err := seed.Demo(ctx, store, svc, os.Getenv("SEED_PASSWORD"))
		if err == nil {
			fmt.Println(map[bool]string{true: "demo data added", false: "database already has users, nothing added"}[added])
		}
		return err
	}
	_, temp, err := svc.CreateUser(ctx, nil, service.NewUser{EmployeeCode: args[1], Name: args[2], Roles: []string{"admin"}})
	if err == nil {
		fmt.Println("one-time password:", temp)
	}
	return err
}
