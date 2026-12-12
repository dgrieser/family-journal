package app

import (
	"crypto/sha256"
	"encoding/base64"
	"log"
	"net/netip"
	"os"
	"strings"
	"time"

	"familyjournal/backend/internal/config"
	"familyjournal/backend/internal/features/calendar"
	"familyjournal/backend/internal/features/campaigns"
	"familyjournal/backend/internal/features/children"
	"familyjournal/backend/internal/features/core"
	"familyjournal/backend/internal/features/dashboard"
	"familyjournal/backend/internal/features/discussions"
	"familyjournal/backend/internal/features/documents"
	"familyjournal/backend/internal/features/finances"
	"familyjournal/backend/internal/features/handovers"
	"familyjournal/backend/internal/features/incidents"
	"familyjournal/backend/internal/features/lists"
	"familyjournal/backend/internal/features/timetable"
	"familyjournal/backend/internal/handlers"
	"familyjournal/backend/internal/middleware"
	"familyjournal/backend/internal/models"
	"familyjournal/backend/internal/platform"
	"familyjournal/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/csrf"
	"github.com/gofiber/fiber/v2/middleware/encryptcookie"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/fiber/v2/middleware/session"
)

// New builds the Fiber app. deps may be nil (tests without a database); then only the
// core journal routes are registered.
func New(cfg config.Config, service *services.Service, store *session.Store, deps *platform.Deps) *fiber.App {
	bodyLimit := int(cfg.MaxUploadMB*1024*1024) + 1024*1024
	if bodyLimit < 4*1024*1024 {
		bodyLimit = 4 * 1024 * 1024
	}
	app := fiber.New(fiber.Config{
		ErrorHandler: handlers.JSONErrorHandler,
		BodyLimit:    bodyLimit,
	})
	app.Get("/healthz", func(c *fiber.Ctx) error {
		return c.SendStatus(fiber.StatusOK)
	})
	app.Use(recover.New())
	app.Use(requestLogger(os.Stdout))
	if len(cfg.CORSOrigins) > 0 {
		for _, origin := range cfg.CORSOrigins {
			if origin == "*" {
				log.Fatal("CORS_ALLOW_ORIGINS cannot contain '*' when AllowCredentials is true")
			}
		}
		app.Use(cors.New(cors.Config{
			AllowOrigins:     strings.Join(cfg.CORSOrigins, ","),
			AllowMethods:     "GET,POST,PUT,PATCH,DELETE,OPTIONS",
			AllowHeaders:     "Origin,Content-Type,Accept,X-CSRF-Token",
			AllowCredentials: true,
		}))
	}
	app.Use(encryptcookie.New(encryptcookie.Config{
		Key: deriveCookieKey(cfg.SessionSecret),
		// Keep CSRF cookie readable by the browser so the SPA can send it in X-CSRF-Token.
		Except: []string{"csrf_"},
	}))
	clientKey := clientKeyFunc(cfg.TrustedProxies)
	if cfg.RateLimitMax > 0 {
		app.Use(limiter.New(limiter.Config{
			Max:          cfg.RateLimitMax,
			Expiration:   time.Duration(cfg.RateLimitTTL) * time.Second,
			KeyGenerator: clientKey,
		}))
	}
	app.Use(csrf.New(csrf.Config{
		KeyLookup:      "header:X-CSRF-Token",
		CookieName:     "csrf_",
		CookieSecure:   cfg.CookieSecure,
		CookieSameSite: "Lax",
		Expiration:     24 * time.Hour,
	}))

	api := app.Group("/api/v1")
	authHandler := &handlers.AuthHandler{Service: service, Store: store}
	adminHandler := &handlers.AdminHandler{Service: service}
	postsHandler := &handlers.PostsHandler{
		Service:      service,
		Store:        store,
		UploadDir:    cfg.UploadDir,
		MaxUploadMB:  cfg.MaxUploadMB,
		AllowedTypes: cfg.AllowedTypes,
	}
	personsHandler := &handlers.PersonsHandler{Service: service, Store: store}
	hashtagsHandler := &handlers.HashtagsHandler{Service: service, Store: store}
	familyHandler := &handlers.FamilyHandler{Service: service, PublicBaseURL: cfg.PublicBaseURL}
	auth := middleware.RequireAuth(store, service)

	api.Post("/auth/register", authHandler.Register)
	api.Post("/auth/login", authHandler.Login)
	api.Post("/auth/logout", authHandler.Logout)
	api.Get("/auth/profile", auth, authHandler.Profile)
	api.Put("/auth/profile", auth, authHandler.UpdateProfile)

	api.Get("/invites/:token", familyHandler.LookupInvite)
	api.Post("/invites/:token/accept", auth, familyHandler.AcceptInvite)
	api.Get("/family", auth, familyHandler.Get)
	api.Put("/family", auth, familyHandler.Update)
	api.Patch("/family/members/:id", auth, familyHandler.UpdateMember)
	api.Delete("/family/members/:id", auth, familyHandler.RemoveMember)
	api.Get("/family/invites", auth, familyHandler.ListInvites)
	api.Post("/family/invites", auth, familyHandler.CreateInvite)
	api.Delete("/family/invites/:id", auth, familyHandler.DeleteInvite)

	admin := api.Group("/admin", auth, middleware.RequireRole(store, models.RoleAdmin))
	admin.Get("/users", adminHandler.ListUsers)
	admin.Patch("/users/:id/role", adminHandler.UpdateRole)
	admin.Patch("/users/:id/active", adminHandler.UpdateActive)

	posts := api.Group("/posts", auth)
	posts.Get("/", postsHandler.List)
	posts.Post("/", postsHandler.Create)
	posts.Get("/:id", postsHandler.Get)
	posts.Put("/:id", postsHandler.Update)
	posts.Delete("/:id", postsHandler.Delete)
	posts.Post("/:id/comments", postsHandler.AddComment)
	posts.Post("/:id/attachments", postsHandler.UploadAttachment)

	api.Put("/comments/:id", auth, postsHandler.UpdateComment)
	api.Delete("/comments/:id", auth, postsHandler.DeleteComment)

	api.Get("/hashtags", auth, hashtagsHandler.List)
	api.Post("/hashtags", auth, hashtagsHandler.Create)
	api.Put("/hashtags/:id", auth, hashtagsHandler.Update)
	api.Delete("/hashtags/:id", auth, hashtagsHandler.Delete)
	api.Get("/attachments/:id/download", auth, postsHandler.DownloadAttachmentByID)
	api.Delete("/attachments/:id", auth, postsHandler.DeleteAttachment)
	api.Get("/persons", auth, personsHandler.List)
	api.Get("/persons/:id", auth, personsHandler.Get)
	api.Post("/persons", auth, personsHandler.Create)
	api.Put("/persons/:id", auth, personsHandler.Update)
	api.Delete("/persons/:id", auth, personsHandler.Delete)

	if deps != nil {
		deps.API = platform.NewRouter(api, auth)
		// Public routes (share links, calendar feeds) are reachable with a token only, so
		// they get a stricter limit of their own, per client like the global limit.
		publicMax := 60
		if cfg.RateLimitMax > 0 {
			publicMax = min(publicMax, cfg.RateLimitMax)
		}
		deps.Public = platform.NewRouter(api.Group("/public"), limiter.New(limiter.Config{
			Max:          publicMax,
			Expiration:   time.Minute,
			KeyGenerator: clientKey,
		}))
		registerFeatures(deps)
	}

	return app
}

// clientKeyFunc identifies the client for rate limits. X-Real-IP is used only
// when the connection comes from a trusted proxy (nginx sets it to the address
// it sees, overwriting any client value); otherwise the connection address
// counts, so clients cannot pick their own key. X-Forwarded-For is not used:
// nginx appends to it, so its first entry is client-controlled.
func clientKeyFunc(trusted []string) func(*fiber.Ctx) string {
	var prefixes []netip.Prefix
	for _, t := range trusted {
		if p, err := netip.ParsePrefix(t); err == nil {
			prefixes = append(prefixes, p.Masked())
		} else if a, err := netip.ParseAddr(t); err == nil {
			prefixes = append(prefixes, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
		} else {
			log.Printf("warning: ignoring invalid TRUSTED_PROXIES entry %q", t)
		}
	}
	return func(c *fiber.Ctx) string {
		peer := c.Context().RemoteIP().String()
		addr, err := netip.ParseAddr(peer)
		if err != nil {
			return peer
		}
		addr = addr.Unmap()
		for _, p := range prefixes {
			if p.Contains(addr) {
				if realIP := strings.TrimSpace(c.Get("X-Real-IP")); realIP != "" {
					return realIP
				}
				break
			}
		}
		return addr.String()
	}
}

// registerFeatures adds every feature module. Each module owns its routes and jobs.
func registerFeatures(d *platform.Deps) {
	core.Register(d)
	calendar.Register(d)
	campaigns.Register(d)
	children.Register(d)
	documents.Register(d)
	timetable.Register(d)
	lists.Register(d)
	handovers.Register(d)
	finances.Register(d)
	discussions.Register(d)
	incidents.Register(d)
	dashboard.Register(d)
}

func deriveCookieKey(secret string) string {
	hash := sha256.Sum256([]byte(secret))
	return base64.StdEncoding.EncodeToString(hash[:])
}
