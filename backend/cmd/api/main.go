package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	activetripgps "github.com/glimp-ly/oneroute/backend/internal/modules/active_trip_gps"
	authidentity "github.com/glimp-ly/oneroute/backend/internal/modules/auth_identity"
	messagingsafetysupport "github.com/glimp-ly/oneroute/backend/internal/modules/messaging_safety_support"
	paymentswallets "github.com/glimp-ly/oneroute/backend/internal/modules/payments_wallets"
	routestrips "github.com/glimp-ly/oneroute/backend/internal/modules/routes_trips"
	searchbookings "github.com/glimp-ly/oneroute/backend/internal/modules/search_bookings"
	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/config"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/glimp-ly/oneroute/backend/internal/shared/realtime"
	"github.com/glimp-ly/oneroute/backend/internal/shared/scheduler"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
)

const (
	defaultRESTTimeout       = 15 * time.Second
	defaultShutdownTimeout   = 10 * time.Second
	defaultReadHeaderTimeout = 10 * time.Second
	defaultIdleTimeout       = 60 * time.Second
	defaultMaxHeaderBytes    = 1 << 16
	healthCacheTTL           = 30 * time.Second
)

// AppDependencies groups initialized shared infrastructure and providers.
type AppDependencies struct {
	Wallet           contracts.WalletPort
	Config           *config.Config
	Logger           *slog.Logger
	Pool             *pgxpool.Pool
	DBHealthCheck    func(ctx context.Context) (string, error)
	Storage          storage.StorageProvider
	Routing          geo.RoutingProvider
	PaymentGateway   providers.PaymentGateway
	IdentityProvider providers.IdentityProvider
	OTPProvider      providers.OTPProvider
	AdminNotifier    providers.AdminNotifier
	Hub              *realtime.Hub
	PushProvider     realtime.PushProvider
	AuthManager      *auth.Manager
	AuthMiddleware   *auth.Middleware
	Scheduler        *scheduler.Runner
}

// NewRouter builds the HTTP and WebSocket router using shared middlewares.
func NewRouter(deps AppDependencies) http.Handler {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}

	var allowedOrigins []string
	timezone := db.DefaultTimezone
	if deps.Config != nil {
		allowedOrigins = deps.Config.App.CORSAllowedOrigins
		if deps.Config.App.Timezone != "" {
			timezone = deps.Config.App.Timezone
		}
	}

	r := chi.NewRouter()
	r.Use(httpx.RequestID)
	r.Use(httpx.StructuredLogger(logger))
	r.Use(httpx.Recoverer(logger))
	r.Use(httpx.CORS(allowedOrigins))

	r.Get("/livez", livenessHandler)
	healthLimiter := httpx.NewRateLimiter(20, time.Minute, nil)
	r.With(healthLimiter.Middleware, httpx.Timeout(defaultRESTTimeout)).Get("/healthz", healthHandler(deps, timezone))

	r.Route("/api/v1", func(api chi.Router) {
		// The GPS and chat WebSocket handlers are assigned once their services are built below.
		var gpsHandler realtime.ClientMessageHandler
		var chatHandler realtime.ClientMessageHandler
		if deps.Hub != nil && deps.AuthMiddleware != nil {
			// WebSocket connections are long-lived, so they intentionally omit httpx.Timeout.
			api.Get("/ws", deps.Hub.ServeWS(
				deps.AuthMiddleware.AuthenticateToken,
				defaultRoomAuthorizer(deps.Pool),
				func(ctx context.Context, userID uuid.UUID, msg realtime.ClientMessage) {
					if gpsHandler != nil {
						gpsHandler(ctx, userID, msg)
					}
					if chatHandler != nil {
						chatHandler(ctx, userID, msg)
					}
				},
			))
		}

		restLimiter := httpx.NewRateLimiter(180, time.Minute, nil)
		api.Group(func(rest chi.Router) {
			rest.Use(restLimiter.Middleware)
			rest.Use(httpx.LimitRequestBody(0))
			rest.Use(httpx.Gzip)
			rest.Use(httpx.Timeout(defaultRESTTimeout))

			// Module mount hooks (each module owns its routes.go and wires here with coordination):
			walletPort := deps.Wallet
			if walletPort == nil && deps.Pool != nil {
				walletPort = paymentswallets.NewPortWithGateway(deps.Pool, deps.PaymentGateway)
			}
			var identityPort contracts.IdentityPort
			var authRepo *authidentity.Repository
			var authSvc *authidentity.Service
			dashboardURL := ""
			if deps.Config != nil {
				dashboardURL = deps.Config.App.DashboardPublicURL
			}
			if deps.AuthMiddleware != nil {
				authRepo = authidentity.NewRepository(deps.Pool)
				identityPort = authRepo
				store, _ := deps.Storage.(storage.PresignedStorage)
				var googleClientIDs []string
				if deps.Config != nil {
					googleClientIDs = deps.Config.Providers.GoogleClientIDs
				}
				moduleDeps := authidentity.Dependencies{
					OTP:            deps.OTPProvider,
					Identity:       deps.IdentityProvider,
					AdminNotifier:  deps.AdminNotifier,
					Wallet:         walletPort,
					Storage:        store,
					GoogleVerifier: authidentity.NewGoogleJWKSIDTokenVerifier(googleClientIDs, nil),
					DashboardURL:   dashboardURL,
					Logger:         logger,
				}
				if deps.Config != nil {
					moduleDeps.OTPTTL = deps.Config.Providers.OTPTTL
				}
				authSvc = authidentity.NewService(authRepo, deps.AuthManager, moduleDeps)
				authidentity.NewHandler(authSvc).RegisterRoutes(rest, deps.AuthMiddleware)
			}

			var notificationPort contracts.NotificationPort
			if deps.Pool != nil && deps.AuthMiddleware != nil {
				msgRepo := messagingsafetysupport.NewRepository(deps.Pool)
				msgSvc := messagingsafetysupport.NewService(msgRepo, authRepo, deps.Hub, deps.PushProvider, logger)
				if store, ok := deps.Storage.(storage.PresignedStorage); ok {
					msgSvc.SetStorage(store)
				}
				msgSvc.SetReviewerQueue(authRepo)
				if deps.AdminNotifier != nil {
					msgSvc.SetAdminNotifier(deps.AdminNotifier)
				}
				msgSvc.SetDashboardURL(dashboardURL)
				if authSvc != nil {
					authSvc.SetReportDispatcher(msgSvc)
					authSvc.SetPushProvider(deps.PushProvider)
				}
				chatHandler = msgSvc.HandleWSMessage
				notificationPort = msgSvc
				messagingsafetysupport.RegisterRoutes(rest, messagingsafetysupport.NewHandler(msgSvc), deps.AuthMiddleware)
			}

			if deps.AuthMiddleware != nil {
				searchBookingsSvc := searchbookings.NewService(
					searchbookings.NewRepository(deps.Pool),
					searchbookings.Dependencies{
						Wallet:       walletPort,
						Notification: notificationPort,
						Hub:          deps.Hub,
						Logger:       logger,
					},
				)
				routesTripsSvc := routestrips.NewService(
					routestrips.NewRepository(deps.Pool),
					routestrips.Dependencies{
						Routing:      deps.Routing,
						Wallet:       walletPort,
						Booking:      searchBookingsSvc.Port(),
						Notification: notificationPort,
						Hub:          deps.Hub,
						Logger:       logger,
					},
				)
				searchBookingsSvc.SetTripPort(routesTripsSvc.Port())

				routestrips.NewHandler(routesTripsSvc).RegisterRoutes(rest, deps.AuthMiddleware)
				searchbookings.NewHandler(searchBookingsSvc).RegisterRoutes(rest, deps.AuthMiddleware)

				// Modulo 4: active_trip_gps consumes the ports owned by other modules.
				if deps.Pool != nil {
					// Only the public cloud URL is used: APP_BASE_URL defaults to localhost,
					// which would produce unusable links on physical phones.
					trackingBaseURL := ""
					if deps.Config != nil {
						trackingBaseURL = deps.Config.App.CloudPublicAPIURL
					}
					trackingSvc := activetripgps.NewService(
						activetripgps.NewRepository(deps.Pool),
						activetripgps.Dependencies{
							Booking:       searchBookingsSvc.Port(),
							Wallet:        walletPort,
							Notification:  notificationPort,
							Identity:      identityPort,
							Trip:          routesTripsSvc.Port(),
							Hub:           deps.Hub,
							Logger:        logger,
							PublicBaseURL: trackingBaseURL,
						},
					)
					gpsHandler = trackingSvc.HandleWSMessage
					activetripgps.NewHandler(trackingSvc).RegisterRoutes(rest, deps.AuthMiddleware)
				}
			}
			if deps.Pool != nil && deps.AuthMiddleware != nil {
				paymentsPort, _ := walletPort.(*paymentswallets.Port)
				if paymentsPort == nil {
					paymentsPort = paymentswallets.NewPortWithGateway(deps.Pool, deps.PaymentGateway)
				}
				paymentsSvc := paymentswallets.NewService(
					paymentswallets.NewRepository(deps.Pool),
					paymentswallets.Dependencies{
						Port:         paymentsPort,
						Gateway:      deps.PaymentGateway,
						Notification: notificationPort,
						Logger:       logger,
					},
				)
				paymentswallets.NewHandler(paymentsSvc).RegisterRoutes(rest, deps.AuthMiddleware)
			}
		})
	})

	return r
}

func livenessHandler(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"}, nil)
}

func healthHandler(deps AppDependencies, timezone string) http.HandlerFunc {
	var (
		mu         sync.Mutex
		cachedAt   time.Time
		cachedCode int
		cachedBody map[string]any
	)

	return func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		mu.Lock()
		if cachedBody != nil && now.Sub(cachedAt) < healthCacheTTL {
			code := cachedCode
			body := cachedBody
			mu.Unlock()
			httpx.WriteJSON(w, code, body, nil)
			return
		}

		ctx := r.Context()
		postgisVersion, dbErr := checkDatabaseHealth(ctx, deps)
		storageStatus := "ok"
		storageErr := checkStorageHealth(ctx, deps.Storage)

		var (
			code int
			body map[string]any
		)
		if dbErr != nil || storageErr != nil {
			errParts := make([]string, 0, 2)
			dbStatus := postgisVersion
			if dbErr != nil {
				dbStatus = "error"
				errParts = append(errParts, "db: check failed")
			}
			if storageErr != nil {
				storageStatus = "error"
				errParts = append(errParts, "storage: check failed")
			}
			code = http.StatusServiceUnavailable
			body = map[string]any{
				"status":   "unhealthy",
				"postgis":  dbStatus,
				"storage":  storageStatus,
				"timezone": timezone,
				"details":  strings.Join(errParts, "; "),
			}
		} else {
			code = http.StatusOK
			body = map[string]any{
				"status":   "ok",
				"postgis":  postgisVersion,
				"storage":  storageStatus,
				"timezone": timezone,
			}
		}

		if ctx.Err() == nil {
			cachedAt = time.Now()
			cachedCode = code
			cachedBody = body
		}
		mu.Unlock()

		httpx.WriteJSON(w, code, body, nil)
	}
}

func checkDatabaseHealth(ctx context.Context, deps AppDependencies) (string, error) {
	if deps.DBHealthCheck != nil {
		return deps.DBHealthCheck(ctx)
	}
	if deps.Pool == nil {
		return "", errors.New("database pool is nil")
	}
	var version string
	if err := deps.Pool.QueryRow(ctx, "SELECT PostGIS_Version()").Scan(&version); err != nil {
		return "", err
	}
	return version, nil
}

func checkStorageHealth(ctx context.Context, store storage.StorageProvider) error {
	if store == nil {
		return errors.New("storage provider is nil")
	}
	return store.HealthCheck(ctx)
}

func defaultRoomAuthorizer(pool *pgxpool.Pool) realtime.RoomAuthorizer {
	return func(ctx context.Context, userID uuid.UUID, room string) error {
		if room == routestrips.RouteRequestsRoom && userID != uuid.Nil {
			return nil
		}
		prefix, rawID, ok := strings.Cut(room, ":")
		if !ok {
			return httpx.BadRequest("invalid room format")
		}
		targetID, err := uuid.Parse(rawID)
		if err != nil {
			return httpx.BadRequest("invalid room identifier")
		}

		switch prefix {
		case "user":
			if targetID != userID {
				return httpx.Forbidden("cannot subscribe to another user room")
			}
			return nil
		case "trip":
			if pool == nil {
				return nil
			}
			var allowed bool
			err := pool.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM viaje WHERE id = $1 AND conductor_id = $2
					UNION ALL
					SELECT 1 FROM reserva WHERE viaje_id = $1 AND pasajero_id = $2
					  AND estado IN ('esperando_pasajero', 'confirmada', 'en_curso')
				)`, targetID, userID).Scan(&allowed)
			if err != nil {
				return err
			}
			if !allowed {
				return httpx.Forbidden("not authorized for trip room")
			}
			return nil
		case "reservation":
			if pool == nil {
				return nil
			}
			var allowed bool
			err := pool.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1
					FROM reserva r
					JOIN viaje v ON v.id = r.viaje_id
					WHERE r.id = $1 AND (r.pasajero_id = $2 OR v.conductor_id = $2)
				)`, targetID, userID).Scan(&allowed)
			if err != nil {
				return err
			}
			if !allowed {
				return httpx.Forbidden("not authorized for reservation room")
			}
			return nil
		default:
			return httpx.BadRequest("unsupported room prefix")
		}
	}
}

func buildDependencies(ctx context.Context, cfg *config.Config, logger *slog.Logger) (*AppDependencies, error) {
	hub := realtime.NewHub(logger)
	selected, err := buildProviders(cfg, hub, logger)
	if err != nil {
		return nil, fmt.Errorf("configurar proveedores: %w", err)
	}

	pool, err := db.NewPool(ctx, cfg.DB.DatabaseURL, cfg.App.Timezone)
	if err != nil {
		return nil, fmt.Errorf("init db pool: %w", err)
	}

	if push, ok := selected.push.(*fcmPush); ok {
		push.devices = authidentity.NewRepository(pool)
	}

	store, err := storage.NewS3Storage(ctx, storage.S3Config{
		Endpoint:            cfg.Storage.Endpoint,
		PublicURL:           cfg.Storage.PublicURL,
		Region:              cfg.Storage.Region,
		AccessKeyID:         cfg.Storage.AccessKey,
		SecretAccessKey:     cfg.Storage.SecretKey,
		PublicBucket:        cfg.Storage.BucketPublic,
		PrivateBucket:       cfg.Storage.BucketPrivate,
		UsePathStyle:        cfg.Storage.UsePathStyle,
		DefaultPresignedTTL: cfg.Storage.PresignedTTL,
	})
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("init storage: %w", err)
	}

	routing, err := geo.NewRoutingProvider(
		cfg.Routing.Provider,
		cfg.Routing.OSRMBaseURL,
		cfg.Routing.OSRMLocalURL,
		cfg.Routing.Timeout,
	)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("init routing provider: %w", err)
	}

	authMgr, err := auth.NewManager(
		cfg.JWT.AccessSecret,
		cfg.JWT.RefreshSecret,
		cfg.JWT.AccessTTL,
		cfg.JWT.RefreshTTL,
	)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("init auth manager: %w", err)
	}

	walletPort := paymentswallets.NewPortWithGateway(pool, selected.payment)

	runner := scheduler.NewRunner(pool, scheduler.Options{
		CreditReleaser:           walletPort,
		RatingRecalculator:       authidentity.NewRepository(pool),
		HoldPollInterval:         cfg.Scheduler.HoldPollInterval,
		CreditsPollInterval:      cfg.Scheduler.CreditsPollInterval,
		RatingsPollInterval:      cfg.Scheduler.RatingsPollInterval,
		GPSRetentionPollInterval: cfg.Scheduler.GPSRetentionPollInterval,
		Enabled:                  cfg.Scheduler.Enabled,
		Logger:                   logger,
		Publisher:                hub,
	})

	deps := &AppDependencies{
		Wallet:           walletPort,
		Config:           cfg,
		Logger:           logger,
		Pool:             pool,
		Storage:          store,
		Routing:          routing,
		PaymentGateway:   selected.payment,
		IdentityProvider: selected.identity,
		OTPProvider:      selected.otp,
		AdminNotifier:    selected.adminNotifier,
		Hub:              hub,
		PushProvider:     selected.push,
		AuthManager:      authMgr,
		AuthMiddleware:   auth.NewMiddleware(authMgr, pool),
		Scheduler:        runner,
	}

	return deps, nil
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	internalPort, err := internalAPIPort(os.Getenv("INTERNAL_API_PORT"), cfg.App.Port)
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	deps, err := buildDependencies(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer deps.Pool.Close()

	hubDone := make(chan struct{})
	go func() {
		defer close(hubDone)
		deps.Hub.Run(ctx)
	}()

	deps.Scheduler.Start(ctx)

	router := NewRouter(*deps)
	servers := []*http.Server{newHTTPServer(cfg.App.Port, publicAPIHandler(router))}
	if internalPort != 0 {
		servers = append(servers, newHTTPServer(internalPort, internalAPIHandler(router)))
	}
	errCh := make(chan error, len(servers))
	for _, server := range servers {
		go func() {
			logger.Info("api server starting", slog.String("addr", server.Addr), slog.String("env", cfg.App.Env))
			if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
		}()
	}

	var serveErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case serveErr = <-errCh:
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), defaultShutdownTimeout)
	defer cancel()

	for _, server := range servers {
		if shutdownErr := server.Shutdown(shutdownCtx); shutdownErr != nil {
			logger.Error("http server shutdown error", slog.String("addr", server.Addr), slog.Any("error", shutdownErr))
			_ = server.Close()
		}
	}

	stop()
	deps.Scheduler.Wait()
	<-hubDone
	logger.Info("api server stopped cleanly")
	return serveErr
}

func main() {
	migrateUp := flag.Bool("migrate", false, "run pending PostgreSQL goose migrations and exit")
	migrateStatus := flag.Bool("migrate-status", false, "print PostgreSQL goose migration status and exit")
	migrationsDir := flag.String("migrations-dir", "migrations", "directory containing SQL goose migrations")
	flag.Parse()

	if *migrateUp || *migrateStatus {
		action := "status"
		if *migrateUp {
			action = "up"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := runMigrations(ctx, *migrationsDir, action); err != nil {
			slog.Error("migration error", slog.Any("error", err))
			os.Exit(1)
		}
		return
	}

	if err := run(); err != nil {
		slog.Error("fatal application error", slog.Any("error", err))
		os.Exit(1)
	}
}
