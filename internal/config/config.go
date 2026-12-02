package config

import (
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

var k = koanf.New(".")

type Config struct {
	Server   ServerConfig
	Postgres PostgresConfig
	R2       R2Config
	Stripe   StripeConfig
	Jaeger   JaegerConfig
	//Prometheus PrometheusConfig
	JWT     JWTokenConfig
	Refresh RefreshConfig
	Code    RecoveryCodeConfig
	Options Options
	Mail    Mailer
}

type ServerConfig struct {
	Port              int           `koanf:"port"`
	Env               string        `koanf:"env"` // development, production, local
	Name              string        `koanf:"name"`
	ReadTimeout       time.Duration `koanf:"read_timeout" default:"5s"`
	ReadHeaderTimeout time.Duration `koanf:"read_header_timeout" default:"5s"`
	IdleTimeout       time.Duration `koanf:"idle_timeout" default:"5s"`
	WriteTimeout      time.Duration `koanf:"write_timeout" default:"5s"`
	// CIDRs of reverse proxies allowed to set X-Forwarded-For.
	// Empty = no proxy in front, client IP is taken from the TCP connection.
	TrustedProxies []string `koanf:"trusted_proxies"`
	// Extra browser origins allowed to call the API (CORS); options.frontend_url is always allowed.
	CORSOrigins []string `koanf:"cors_origins"`
}

type PostgresConfig struct {
	DSN                       string        `koanf:"dsn"`
	MaxConnections            int           `koanf:"max_connections" default:"20"`
	MinConnections            int           `koanf:"min_connections" default:"5"`
	MaxConnectionLifetime     time.Duration `koanf:"max_connection_lifetime" default:"1h"`
	MaxConnectionIdleLifetime time.Duration `koanf:"max_connection_idle_time" default:"30m"`
	HealthCheckPeriod         time.Duration `koanf:"health_check_period" default:"10s"`
}

// R2Config — Cloudflare R2 via its S3-compatible API.
// Only the S3 access key pair is needed; a Cloudflare API token is not used at runtime.
type R2Config struct {
	AccountID       string `koanf:"account_id"`
	AccessKeyID     string `koanf:"access_key_id"`
	SecretAccessKey string `koanf:"secret_access_key"`
	// Public bucket: avatars, page backgrounds, music — served directly via PublicBaseURL.
	PublicBucket string `koanf:"public_bucket"`
	// Private bucket: paid post media — served only via short-lived presigned GET URLs.
	PrivateBucket string `koanf:"private_bucket"`
	// r2.dev subdomain or custom domain bound to the public bucket, no trailing slash.
	PublicBaseURL string `koanf:"public_base_url"`
	// Lifetime of presigned upload / download URLs.
	PresignTTL time.Duration `koanf:"presign_ttl"`
}

type StripeConfig struct {
	SecretKey     string `koanf:"secret_key"`
	WebhookSecret string `koanf:"webhook_secret"`
}

type JaegerConfig struct {
	Endpoint string  `koanf:"endpoint"`
	Sampler  float64 `koanf:"sampler" default:"1.0"`
}

type JWTokenConfig struct {
	Secret string        `koanf:"secret_key"` //To-Do: make tokenizer!
	TTL    time.Duration `koanf:"ttl"`
}

type RefreshConfig struct {
	HMACSecret string        `koanf:"hmac_secret"`
	TTL        time.Duration `koanf:"refresh_ttl"`
}

type RecoveryCodeConfig struct {
	HMACSecret string        `koanf:"hmac_secret"`
	TTL        time.Duration `koanf:"code_ttl"` // password reset: the user is waiting for it right now
	// email verification: sent on register, the user may open the email much later
	VerifyTTL time.Duration `koanf:"verify_ttl"`
}

type Mailer struct {
	ResendAPIKey string `koanf:"resend_api_key"`
	From         string `koanf:"from"`
	Secret       string `koanf:"secret_key"`
}

type Options struct {
	BaseUrl string `koanf:"baseurl"`
	// where the Vue app lives; used for links that open the frontend (e.g. page referral links)
	FrontendURL string `koanf:"frontend_url"`
}

func LoadConfig() *Config {
	k := koanf.New(".")

	_ = godotenv.Load()

	// APP_CONFIG_PATH lets a container point at a mounted file (e.g. /app/config.yaml)
	configPath := os.Getenv("APP_CONFIG_PATH")
	if configPath == "" {
		configPath = findConfigFile()
	}
	if err := k.Load(file.Provider(configPath), yaml.Parser()); err != nil {
		fmt.Printf("Warning: %s not found, relying on env vars\n", configPath)
	}

	// list-valued settings come from env as comma-separated strings
	listKeys := map[string]bool{"server.cors_origins": true, "server.trusted_proxies": true}

	if err := k.Load(env.ProviderWithValue("", ".", func(s, value string) (string, interface{}) {
		key := envKey(s)
		if listKeys[key] {
			return key, splitList(value)
		}
		return key, value
	}), nil); err != nil {
		log.Fatalf("Error loading env vars: %v", err)
	}

	var cfg Config
	if err := k.Unmarshal("", &cfg); err != nil {
		log.Fatalf("Error unmarshaling config: %v", err)
	}

	if cfg.Code.HMACSecret == "" {
		log.Fatal("APP_RECOVERY_CODE_HMAC_SECRET_KEY is not set")
	}

	if cfg.Code.VerifyTTL == 0 {
		cfg.Code.VerifyTTL = 24 * time.Hour
	}

	if cfg.Server.Port == 0 {
		cfg.Server.Port = 8080
	}
	if cfg.Server.Env == "" {
		cfg.Server.Env = "development"
	}
	if cfg.Server.Name == "" {
		cfg.Server.Name = "local_project"
	}
	// server timeouts: 0 would mean "no timeout" in net/http
	for _, d := range []*time.Duration{&cfg.Server.ReadTimeout, &cfg.Server.ReadHeaderTimeout, &cfg.Server.IdleTimeout, &cfg.Server.WriteTimeout} {
		if *d == 0 {
			*d = 5 * time.Second
		}
	}
	if cfg.R2.PresignTTL == 0 {
		cfg.R2.PresignTTL = 15 * time.Minute
	}
	cfg.R2.PublicBaseURL = strings.TrimRight(cfg.R2.PublicBaseURL, "/")
	cfg.Options.FrontendURL = strings.TrimRight(cfg.Options.FrontendURL, "/")

	// the frontend always calls its own API, so its origin is always allowed;
	// cors_origins only adds extra origins on top of it
	if cfg.Options.FrontendURL != "" && !slices.Contains(cfg.Server.CORSOrigins, cfg.Options.FrontendURL) {
		cfg.Server.CORSOrigins = append([]string{cfg.Options.FrontendURL}, cfg.Server.CORSOrigins...)
	}

	if cfg.Server.Env == "production" {
		if err := checkProductionSecrets(&cfg); err != nil {
			log.Fatalf("refusing to start in production: %v", err)
		}
	}

	return &cfg
}

// envKey maps an environment variable name to a koanf config key.
// Explicit names for what is usually set per deploy (secrets, URLs);
// anything else is just lowercased (so `server.port=9090` works too).
func envKey(s string) string {
	switch s {
	case "APP_POSTGRES_DSN":
		return "postgres.dsn"
	case "APP_STRIPE_SECRET_KEY":
		return "stripe.secret_key"
	case "APP_STRIPE_WEBHOOK_SECRET":
		return "stripe.webhook_secret"
	case "APP_JWT_SECRET_KEY":
		return "jwt.secret_key"
	case "APP_HMAC_SECRET_KEY":
		return "refresh.hmac_secret"
	case "APP_R2_ACCOUNT_ID":
		return "r2.account_id"
	case "APP_R2_ACCESS_ID_S3":
		return "r2.access_key_id"
	case "APP_R2_SECRET_ACCESS_KEY":
		return "r2.secret_access_key"
	case "APP_RECOVERY_CODE_HMAC_SECRET_KEY":
		return "code.hmac_secret"
	case "APP_SERVER_ENV":
		return "server.env"
	case "APP_SERVER_PORT":
		return "server.port"
	case "APP_CORS_ORIGINS":
		return "server.cors_origins"
	case "APP_TRUSTED_PROXIES":
		return "server.trusted_proxies"
	case "APP_FRONTEND_URL":
		return "options.frontend_url"
	case "APP_BASE_URL":
		return "options.baseurl"
	case "APP_R2_PUBLIC_BUCKET":
		return "r2.public_bucket"
	case "APP_R2_PRIVATE_BUCKET":
		return "r2.private_bucket"
	case "APP_R2_PUBLIC_BASE_URL":
		return "r2.public_base_url"
	case "APP_RESEND_API_KEY":
		return "mail.resend_api_key"
	case "APP_MAIL_FROM":
		return "mail.from"
	case "APP_MAIL_SECRET_KEY":
		return "mail.secret_key"
	default:
		return strings.ToLower(s)
	}
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// checkProductionSecrets stops a prod start with missing or placeholder secrets:
// a forgotten env var must not silently fall back to the dev value from config.yaml.
func checkProductionSecrets(cfg *Config) error {
	secrets := map[string]string{
		"APP_JWT_SECRET_KEY":                cfg.JWT.Secret,
		"APP_HMAC_SECRET_KEY":               cfg.Refresh.HMACSecret,
		"APP_RECOVERY_CODE_HMAC_SECRET_KEY": cfg.Code.HMACSecret,
		"APP_MAIL_SECRET_KEY":               cfg.Mail.Secret,
	}
	for name, v := range secrets {
		if len(v) < 32 || strings.Contains(v, "supersecret") {
			return fmt.Errorf("%s must be a random value of at least 32 chars (openssl rand -hex 32)", name)
		}
	}
	if cfg.Options.FrontendURL == "" || strings.Contains(cfg.Options.FrontendURL, "localhost") {
		return fmt.Errorf("APP_FRONTEND_URL must be the public frontend URL, got %q", cfg.Options.FrontendURL)
	}

	if cfg.Mail.ResendAPIKey == "" {
		return fmt.Errorf("resend api key is missing")
	}
	return nil
}

func findConfigFile() string {
	paths := []string{
		"config.yaml",
		"./config.yaml",
		"../../config.yaml",
	}

	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "config.yaml"
}

func Get(key string) interface{} {
	return k.String(key)
}

func AskToContinue(sentence string) bool {
	for {
		var resp string
		fmt.Println(sentence)

		_, err := fmt.Scanln(&resp)
		if err != nil {
			fmt.Println("Error reading input, try again...")
			continue
		}

		resp = strings.ToLower(strings.TrimSpace(resp))
		if resp == "y" || resp == "yes" {
			return true

		}
		if resp == "n" || resp == "no" {
			return false
		}
		fmt.Println("Invalid input, try again...")
	}
}
