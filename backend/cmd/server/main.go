package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata" // timezone data for family timezones in minimal container images

	appbuilder "familyjournal/backend/internal/app"
	"familyjournal/backend/internal/config"
	"familyjournal/backend/internal/db"
	"familyjournal/backend/internal/email"
	"familyjournal/backend/internal/files"
	"familyjournal/backend/internal/llm/factory"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/notify"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/repositories"
	"familyjournal/backend/internal/scheduler"
	"familyjournal/backend/internal/services"
	"familyjournal/backend/internal/sessionstore"
	"familyjournal/backend/internal/sharelinks"

	"github.com/gofiber/fiber/v2/middleware/session"
)

func main() {
	cfg := config.Load()
	if cfg.SessionSecret == "" {
		log.Fatal("SESSION_SECRET must be set")
	}
	if cfg.DatabaseDSN == "" {
		log.Fatal("MYSQL_DSN must be set")
	}
	if err := os.MkdirAll(cfg.UploadDir, 0o755); err != nil {
		log.Fatal(err)
	}
	database, err := db.New(cfg.DatabaseDSN, db.Config{
		MaxOpen:     cfg.DBMaxOpen,
		MaxIdle:     cfg.DBMaxIdle,
		MaxLifetime: time.Duration(cfg.DBMaxLifetime) * time.Minute,
	})
	if err != nil {
		log.Fatal(err)
	}
	migrationsDir := "./migrations"
	if _, err := os.Stat(migrationsDir); err != nil {
		migrationsDir = "/app/migrations"
	}
	if err := db.RunMigrations(database, migrationsDir); err != nil {
		log.Fatal(err)
	}
	repo := repositories.New(database)
	if cfg.AdminEmail != "" {
		user, err := repo.GetUserByEmail(cfg.AdminEmail)
		if errors.Is(err, sql.ErrNoRows) {
			log.Printf("admin promotion: no user with email %q exists, skipping", cfg.AdminEmail)
		} else if err != nil {
			log.Printf("admin promotion: failed to retrieve user %q: %v", cfg.AdminEmail, err)
		} else if user.Role == models.RoleAdmin {
			log.Printf("admin promotion: user %q is already admin", cfg.AdminEmail)
		} else {
			if err := repo.UpdateUserRole(user.ID, models.RoleAdmin); err != nil {
				log.Printf("admin promotion: failed to promote %q: %v", cfg.AdminEmail, err)
			} else {
				log.Printf("admin promotion: promoted %q to admin", cfg.AdminEmail)
			}
		}
	}
	emailSender := email.New(email.Config{
		Host:     cfg.SMTPHost,
		Port:     cfg.SMTPPort,
		User:     cfg.SMTPUser,
		Password: cfg.SMTPPassword,
		From:     cfg.SMTPFrom,
	})
	service := services.New(repo, repo, repo, repo, repo, repo, repo, emailSender)
	storage := sessionstore.NewMySQLStore(database)

	store := session.New(session.Config{
		Storage:        storage,
		CookieHTTPOnly: true,
		CookieSecure:   cfg.CookieSecure,
		CookieSameSite: "Lax",
		Expiration:     24 * time.Hour,
		KeyLookup:      "cookie:fj_session",
	})

	sched := scheduler.New(database)
	deps := &platform.Deps{
		DB:      database,
		Config:  cfg,
		Service: service,
		Files: &files.Service{
			DB:           database,
			Dir:          filepath.Join(cfg.UploadDir, "files"),
			MaxBytes:     cfg.MaxUploadMB * 1024 * 1024,
			AllowedTypes: cfg.AllowedTypes,
		},
		Notify:    &notify.Service{DB: database, Email: emailSender, BaseURL: cfg.PublicBaseURL, Async: true},
		Scheduler: sched,
		Share:     &sharelinks.Service{DB: database, BaseURL: cfg.PublicBaseURL},
		LLM:       factory.New(factory.ConfigFromEnv()),
	}
	if deps.LLM.Configured() {
		log.Printf("llm: AI features available")
	} else {
		log.Printf("llm: not configured, AI features disabled")
	}

	app := appbuilder.New(cfg, service, store, deps)

	jobsCtx, stopJobs := context.WithCancel(context.Background())
	defer stopJobs()
	if cfg.SchedulerEnabled {
		sched.Start(jobsCtx)
	}

	listenErrCh := make(chan error, 1)
	go func() {
		if err := app.Listen(":" + cfg.Port); err != nil {
			listenErrCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	select {
	case sig := <-sigCh:
		log.Printf("shutdown signal received: %s", sig.String())
	case err := <-listenErrCh:
		log.Printf("server stopped: %v", err)
	}
	stopJobs()
	if err := app.Shutdown(); err != nil {
		log.Printf("shutdown error: %v", err)
	}
	if err := storage.Close(); err != nil {
		log.Printf("session store close error: %v", err)
	}
	if err := database.Close(); err != nil {
		log.Printf("db close error: %v", err)
	}
}
