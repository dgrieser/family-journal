package config

import (
	"log"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Env           string
	Port          string
	DatabaseDSN   string
	SessionSecret string
	CORSOrigins   []string
	CookieSecure  bool
	UploadDir     string
	MaxUploadMB   int64
	DBMaxOpen     int
	DBMaxIdle     int
	DBMaxLifetime int
	AllowedTypes  []string
	RateLimitMax  int
	RateLimitTTL  int
	AdminEmail    string
	SMTPHost      string
	SMTPPort      int
	SMTPUser      string
	SMTPPassword  string
	SMTPFrom      string
	// PublicBaseURL is the browser-facing origin used in links (invites, iCal feeds, share links).
	PublicBaseURL string
	// HolidaysAPIURL is the OpenHolidays API base URL; empty disables holiday import.
	HolidaysAPIURL string
	// SchedulerEnabled turns the background job runner on or off.
	SchedulerEnabled bool
	// TrustedProxies are the peer addresses or CIDR ranges (the nginx frontend)
	// whose X-Real-IP header names the client for rate limits.
	TrustedProxies []string
}

func Load() Config {
	return Config{
		Env:              getEnv("APP_ENV", "development"),
		Port:             getEnv("PORT", "8080"),
		DatabaseDSN:      getEnv("MYSQL_DSN", ""),
		SessionSecret:    getEnv("SESSION_SECRET", ""),
		CORSOrigins:      getEnvList("CORS_ALLOW_ORIGINS", nil),
		CookieSecure:     getEnv("COOKIE_SECURE", "false") == "true",
		UploadDir:        getEnv("UPLOAD_DIR", "./uploads"),
		MaxUploadMB:      getEnvInt("MAX_UPLOAD_MB", 25),
		DBMaxOpen:        int(getEnvInt("DB_MAX_OPEN", 10)),
		DBMaxIdle:        int(getEnvInt("DB_MAX_IDLE", 5)),
		DBMaxLifetime:    int(getEnvInt("DB_MAX_LIFETIME_MINUTES", 5)),
		AllowedTypes:     getEnvList("ALLOWED_UPLOAD_TYPES", []string{"image/jpeg", "image/png", "image/webp", "image/gif", "application/pdf"}),
		RateLimitMax:     int(getEnvInt("RATE_LIMIT_MAX", 200)),
		RateLimitTTL:     int(getEnvInt("RATE_LIMIT_WINDOW_SECONDS", 60)),
		AdminEmail:       getEnv("ADMIN_EMAIL", ""),
		SMTPHost:         getEnv("SMTP_HOST", ""),
		SMTPPort:         int(getEnvInt("SMTP_PORT", 587)),
		SMTPUser:         getEnv("SMTP_USER", ""),
		SMTPPassword:     getEnv("SMTP_PASSWORD", ""),
		SMTPFrom:         getEnv("SMTP_FROM", ""),
		PublicBaseURL:    strings.TrimRight(getEnv("PUBLIC_BASE_URL", "http://localhost:3000"), "/"),
		HolidaysAPIURL:   getEnvAllowEmpty("HOLIDAYS_API_URL", "https://openholidaysapi.org"),
		SchedulerEnabled: getEnv("SCHEDULER_ENABLED", "true") == "true",
		TrustedProxies:   getEnvList("TRUSTED_PROXIES", []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}),
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func getEnvInt(key string, fallback int64) int64 {
	if value := os.Getenv(key); value != "" {
		if parsed, err := strconv.ParseInt(value, 10, 64); err == nil {
			return parsed
		}
		log.Printf("warning: could not parse env var %s=%q as integer, using fallback %d", key, value, fallback)
	}
	return fallback
}

func getEnvList(key string, fallback []string) []string {
	if value := os.Getenv(key); value != "" {
		parts := strings.Split(value, ",")
		var cleaned []string
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				cleaned = append(cleaned, trimmed)
			}
		}
		if len(cleaned) > 0 {
			return cleaned
		}
	}
	return fallback
}

// getEnvAllowEmpty returns the value when the variable is set, even if it is empty
// (an empty value disables the feature); otherwise the fallback.
func getEnvAllowEmpty(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(value)
	}
	return fallback
}
