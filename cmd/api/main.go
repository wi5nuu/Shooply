package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	fiberrecover "github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/rs/zerolog/log"

	// Internal modules
	authHandler "github.com/shopee-clone/backend/internal/auth/handler"
	authRepo "github.com/shopee-clone/backend/internal/auth/repository"
	authSvc "github.com/shopee-clone/backend/internal/auth/service"
	invDomain "github.com/shopee-clone/backend/internal/inventory/domain"
	invRepo "github.com/shopee-clone/backend/internal/inventory/repository"
	invSvc "github.com/shopee-clone/backend/internal/inventory/service"
	notifRepo "github.com/shopee-clone/backend/internal/notification/repository"
	notifSvc "github.com/shopee-clone/backend/internal/notification/service"
	orderDomain "github.com/shopee-clone/backend/internal/order/domain"
	orderRepo "github.com/shopee-clone/backend/internal/order/repository"
	orderSvc "github.com/shopee-clone/backend/internal/order/service"
	payDomain "github.com/shopee-clone/backend/internal/payment/domain"
	payRepo "github.com/shopee-clone/backend/internal/payment/repository"
	paySvc "github.com/shopee-clone/backend/internal/payment/service"
	productDomain "github.com/shopee-clone/backend/internal/product/domain"
	productRepo "github.com/shopee-clone/backend/internal/product/repository"
	productSvc "github.com/shopee-clone/backend/internal/product/service"
	trackDomain "github.com/shopee-clone/backend/internal/tracking/domain"
	trackRepo "github.com/shopee-clone/backend/internal/tracking/repository"
	trackSvc "github.com/shopee-clone/backend/internal/tracking/service"

	// Infrastructure packages
	"github.com/shopee-clone/backend/pkg/cache"
	"github.com/shopee-clone/backend/pkg/config"
	"github.com/shopee-clone/backend/pkg/database"
	apperrors "github.com/shopee-clone/backend/pkg/errors"
	"github.com/shopee-clone/backend/pkg/logger"
	"github.com/shopee-clone/backend/pkg/middleware"
	"github.com/shopee-clone/backend/pkg/queue"
	"github.com/shopee-clone/backend/pkg/response"
	"github.com/shopee-clone/backend/pkg/telemetry"
)

func main() {
	// === CONFIG ===
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: config error: %v\n", err)
		os.Exit(1)
	}

	// === LOGGER ===
	logger.Init(cfg.App.Env, cfg.App.Debug)
	log.Info().Str("env", cfg.App.Env).Str("port", cfg.App.Port).Msg("Starting Shopee Clone API")

	// === TELEMETRY ===
	shutdownTracer, err := telemetry.InitTracer(cfg.Telemetry)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to initialize tracer, continuing without tracing")
	}

	// === DATABASE ===
	db, err := database.NewPostgres(cfg.Database)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to connect to PostgreSQL")
	}
	defer database.Close(db)

	// === REDIS ===
	redisClient, err := cache.NewRedis(cfg.Redis)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to connect to Redis")
	}
	defer redisClient.Close()

	// === RABBITMQ ===
	mqClient, err := queue.NewRabbitMQ(cfg.RabbitMQ)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to connect to RabbitMQ")
	}
	defer mqClient.Close()

	// === REPOSITORIES ===
	userRepo := authRepo.NewUserRepository(db)
	tokenRepo := authRepo.NewTokenRepository(db)
	prodRepo := productRepo.NewProductRepository(db)
	invRepository := invRepo.NewInventoryRepository(db)
	ordRepo := orderRepo.NewOrderRepository(db)
	payRepository := payRepo.NewPaymentRepository(db)
	trackRepository := trackRepo.NewTrackingRepository(db)
	notifRepository := notifRepo.NewNotificationRepository(db)

	// === SERVICES ===
	authService := authSvc.NewAuthService(userRepo, tokenRepo, redisClient, mqClient, cfg.JWT)
	inventoryService := invSvc.NewInventoryService(invRepository, redisClient, mqClient)
	productService := productSvc.NewProductService(prodRepo, redisClient)
	orderService := orderSvc.NewOrderService(ordRepo, inventoryService, redisClient, mqClient)
	paymentService := paySvc.NewPaymentService(payRepository, orderService, mqClient)
	notifService := notifSvc.NewNotificationService(notifRepository, redisClient)
	trackerService := trackSvc.NewTrackerService(trackRepository)

	// === NOTIFICATION CONSUMER (async) ===
	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()

	if err := mqClient.Consume(bgCtx, queue.ConsumeConfig{
		QueueName:  "notification.orders",
		BindingKey: "order.*",
		MaxRetries: 3,
	}, func(ctx context.Context, msg queue.Message) error {
		return notifService.HandleOrderEvent(ctx, msg)
	}); err != nil {
		log.Warn().Err(err).Msg("Failed to start notification consumer")
	}

	// === SCHEDULER (goroutine pool) ===
	go runScheduler(bgCtx, orderService, inventoryService)

	// === FIBER APP ===
	app := fiber.New(fiber.Config{
		AppName:      cfg.App.Name,
		ReadTimeout:  cfg.App.ReadTimeout,
		WriteTimeout: cfg.App.WriteTimeout,
		BodyLimit:    cfg.App.MaxBodySize,
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			return response.Err(c, err)
		},
	})

	// === GLOBAL MIDDLEWARE ===
	app.Use(middleware.RequestID())
	app.Use(middleware.SecurityHeaders())
	app.Use(middleware.CORS(cfg.CORS.Origins()))
	app.Use(compress.New(compress.Config{Level: compress.LevelBestSpeed}))
	app.Use(fiberrecover.New())
	app.Use(middleware.Logger())

	// === HEALTH ENDPOINTS ===
	app.Get("/health/live", func(c *fiber.Ctx) error {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "alive"})
	})
	app.Get("/health/ready", func(c *fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.UserContext(), 3*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"status": "not_ready", "reason": "database unavailable"})
		}
		if err := redisClient.Raw().Ping(ctx).Err(); err != nil {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"status": "not_ready", "reason": "cache unavailable"})
		}
		return c.Status(fiber.StatusOK).JSON(fiber.Map{"status": "ready"})
	})

	// === ROUTE REGISTRATION ===
	v1 := app.Group("/api/v1")

	// Auth routes (rate-limited)
	authRateLimit := middleware.RateLimit(redisClient, 5, time.Minute, func(c *fiber.Ctx) string { return c.IP() })
	auth := v1.Group("/auth")
	aHandler := authHandler.NewAuthHandler(authService)
	auth.Post("/register", authRateLimit, aHandler.Register)
	auth.Post("/login", authRateLimit, aHandler.Login)
	auth.Post("/refresh", aHandler.RefreshToken)

	// Authenticated auth routes
	authMW := middleware.Auth(cfg.JWT.AccessSecret)
	auth.Post("/logout", authMW, aHandler.Logout)
	auth.Get("/me", authMW, aHandler.GetProfile)
	auth.Put("/password", authMW, aHandler.ChangePassword)

	// Product routes
	_ = productService // handlers would be registered here (same pattern as auth)
	_ = paymentService
	_ = trackerService

	registerProductRoutes(v1, authMW, productService, cfg)
	registerInventoryRoutes(v1, authMW, inventoryService)
	registerOrderRoutes(v1, authMW, orderService)
	registerPaymentRoutes(v1, authMW, paymentService)
	registerTrackingRoutes(v1, trackerService)
	registerNotificationRoutes(v1, authMW, notifService)

	// 404
	app.Use(func(c *fiber.Ctx) error {
		return response.Err(c, apperrors.New(apperrors.ErrCodeNotFound, "Route not found"))
	})

	// === PROMETHEUS METRICS (separate port) ===
	go func() {
		mux := http.NewServeMux()
		mux.Handle("/metrics", promhttp.Handler())
		addr := ":" + cfg.Telemetry.PrometheusPort
		log.Info().Str("addr", addr).Msg("Prometheus metrics server starting")
		if err := http.ListenAndServe(addr, mux); err != nil {
			log.Error().Err(err).Msg("Metrics server error")
		}
	}()

	// === GRACEFUL SHUTDOWN ===
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)

	go func() {
		if err := app.Listen(":" + cfg.App.Port); err != nil {
			log.Fatal().Err(err).Msg("Server failed to start")
		}
	}()

	log.Info().Str("port", cfg.App.Port).Msg("Server started successfully")

	<-quit
	log.Info().Msg("Shutdown signal received, draining connections...")

	// Give handlers 30s to complete
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Stop background workers
	bgCancel()
	trackerService.Shutdown() // flush remaining events

	if err := app.ShutdownWithContext(shutdownCtx); err != nil {
		log.Error().Err(err).Msg("Server forced to shut down")
	}

	if shutdownTracer != nil {
		_ = shutdownTracer(shutdownCtx)
	}

	log.Info().Msg("Server exited cleanly")
}

// runScheduler runs periodic background jobs in a controlled goroutine pool.
func runScheduler(ctx context.Context, orderSvc orderSvc.OrderService, invSvc invSvc.InventoryService) {
	orderCancelTicker := time.NewTicker(5 * time.Minute)
	reservationExpireTicker := time.NewTicker(2 * time.Minute)

	defer orderCancelTicker.Stop()
	defer reservationExpireTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-orderCancelTicker.C:
			go func() {
				if err := orderSvc.CancelPendingOrders(context.Background()); err != nil {
					log.Error().Err(err).Msg("Scheduler: CancelPendingOrders failed")
				}
			}()
		case <-reservationExpireTicker.C:
			go func() {
				if err := invSvc.ExpireReservations(context.Background()); err != nil {
					log.Error().Err(err).Msg("Scheduler: ExpireReservations failed")
				}
			}()
		}
	}
}

// Route registration stubs (full handlers follow the same pattern as AuthHandler)
func registerProductRoutes(v1 fiber.Router, authMW fiber.Handler, svc productSvc.ProductService, cfg *config.Config) {
	products := v1.Group("/products")
	products.Get("/", func(c *fiber.Ctx) error {
		filter := parsProductFilter(c)
		result, err := svc.List(c.UserContext(), filter)
		if err != nil {
			return response.Err(c, err)
		}
		return response.CursorPaginated(c, result.Products, &response.CursorMeta{
			NextCursor: result.NextCursor, HasMore: result.HasMore, Limit: filter.Limit,
		})
	})
	products.Get("/:id", func(c *fiber.Ctx) error {
		p, err := svc.GetByID(c.UserContext(), c.Params("id"))
		if err != nil {
			return response.Err(c, err)
		}
		return response.Success(c, p)
	})
	products.Get("/categories", func(c *fiber.Ctx) error {
		cats, err := svc.ListCategories(c.UserContext())
		if err != nil {
			return response.Err(c, err)
		}
		return response.Success(c, cats)
	})
	products.Use(authMW)
	products.Post("/", middleware.RequireRole(middleware.RoleSeller, middleware.RoleAdmin), func(c *fiber.Ctx) error {
		var req productDomain.CreateProductRequest
		if err := c.BodyParser(&req); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid body"))
		}
		p, err := svc.Create(c.UserContext(), middleware.GetUserID(c), &req)
		if err != nil {
			return response.Err(c, err)
		}
		return response.Created(c, p)
	})
	products.Patch("/:id", middleware.RequireRole(middleware.RoleSeller, middleware.RoleAdmin), func(c *fiber.Ctx) error {
		var req productDomain.UpdateProductRequest
		if err := c.BodyParser(&req); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid body"))
		}
		p, err := svc.Update(c.UserContext(), c.Params("id"), middleware.GetUserID(c), &req)
		if err != nil {
			return response.Err(c, err)
		}
		return response.Success(c, p)
	})
	products.Delete("/:id", middleware.RequireRole(middleware.RoleSeller, middleware.RoleAdmin), func(c *fiber.Ctx) error {
		if err := svc.Delete(c.UserContext(), c.Params("id"), middleware.GetUserID(c)); err != nil {
			return response.Err(c, err)
		}
		return response.NoContent(c)
	})
}

func registerInventoryRoutes(v1 fiber.Router, authMW fiber.Handler, svc invSvc.InventoryService) {
	inv := v1.Group("/inventory", authMW)
	inv.Get("/stock/:variantId", func(c *fiber.Ctx) error {
		s, err := svc.GetStock(c.UserContext(), c.Params("variantId"))
		if err != nil {
			return response.Err(c, err)
		}
		return response.Success(c, s)
	})
	inv.Post("/adjust", middleware.RequireRole(middleware.RoleSeller, middleware.RoleAdmin), func(c *fiber.Ctx) error {
		var req invDomain.AdjustStockRequest
		if err := c.BodyParser(&req); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid body"))
		}
		if err := svc.AdjustStock(c.UserContext(), &req, middleware.GetUserID(c)); err != nil {
			return response.Err(c, err)
		}
		return response.NoContent(c)
	})
}

func registerOrderRoutes(v1 fiber.Router, authMW fiber.Handler, svc orderSvc.OrderService) {
	orders := v1.Group("/orders", authMW)
	orders.Get("/cart", func(c *fiber.Ctx) error {
		cart, err := svc.GetCart(c.UserContext(), middleware.GetUserID(c))
		if err != nil {
			return response.Err(c, err)
		}
		return response.Success(c, cart)
	})
	orders.Post("/cart", func(c *fiber.Ctx) error {
		var req orderDomain.AddToCartRequest
		if err := c.BodyParser(&req); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid body"))
		}
		cart, err := svc.AddToCart(c.UserContext(), middleware.GetUserID(c), &req)
		if err != nil {
			return response.Err(c, err)
		}
		return response.Success(c, cart)
	})
	orders.Post("/checkout", func(c *fiber.Ctx) error {
		var req orderDomain.CheckoutRequest
		if err := c.BodyParser(&req); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid body"))
		}
		idempotencyKey := c.Get("Idempotency-Key")
		if idempotencyKey == "" {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Idempotency-Key header required"))
		}
		orders, err := svc.Checkout(c.UserContext(), middleware.GetUserID(c), idempotencyKey, &req)
		if err != nil {
			return response.Err(c, err)
		}
		return response.Created(c, orders)
	})
	orders.Get("/", func(c *fiber.Ctx) error {
		filter := orderDomain.OrderFilter{
			UserID: middleware.GetUserID(c),
			Status: c.Query("status"),
			Cursor: c.Query("cursor"),
			Limit:  c.QueryInt("limit", 20),
		}
		result, err := svc.ListOrders(c.UserContext(), filter)
		if err != nil {
			return response.Err(c, err)
		}
		return response.CursorPaginated(c, result.Orders, &response.CursorMeta{
			NextCursor: result.NextCursor, HasMore: result.HasMore, Limit: filter.Limit,
		})
	})
	orders.Get("/:id", func(c *fiber.Ctx) error {
		order, err := svc.GetOrder(c.UserContext(), c.Params("id"), middleware.GetUserID(c))
		if err != nil {
			return response.Err(c, err)
		}
		return response.Success(c, order)
	})
	orders.Patch("/:id/status", middleware.RequireRole(middleware.RoleSeller, middleware.RoleAdmin), func(c *fiber.Ctx) error {
		var body struct {
			Status string  `json:"status"`
			Reason *string `json:"reason"`
		}
		if err := c.BodyParser(&body); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid body"))
		}
		if err := svc.UpdateStatus(c.UserContext(), c.Params("id"), orderDomain.OrderStatus(body.Status), body.Reason); err != nil {
			return response.Err(c, err)
		}
		return response.NoContent(c)
	})
}

func registerPaymentRoutes(v1 fiber.Router, authMW fiber.Handler, svc paySvc.PaymentService) {
	payments := v1.Group("/payments", authMW)
	payments.Post("/", func(c *fiber.Ctx) error {
		var req payDomain.CreatePaymentRequest
		if err := c.BodyParser(&req); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid body"))
		}
		p, err := svc.CreatePayment(c.UserContext(), middleware.GetUserID(c), &req)
		if err != nil {
			return response.Err(c, err)
		}
		return response.Created(c, p)
	})
	// Webhook — no auth, validated by signature
	v1.Post("/webhook/payment", func(c *fiber.Ctx) error {
		var payload payDomain.WebhookPayload
		if err := c.BodyParser(&payload); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid webhook payload"))
		}
		if err := svc.HandleWebhook(c.UserContext(), &payload); err != nil {
			return response.Err(c, err)
		}
		return response.NoContent(c)
	})
}

func registerTrackingRoutes(v1 fiber.Router, svc *trackSvc.TrackerService) {
	tracking := v1.Group("/track")
	tracking.Post("/", func(c *fiber.Ctx) error {
		var req trackDomain.TrackRequest
		if err := c.BodyParser(&req); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid body"))
		}
		userID, _ := c.Locals("user_id").(string)
		svc.Track(c.UserContext(), &req, userID, c.IP(), c.Get("User-Agent"))
		return response.NoContent(c) // Non-blocking: returns immediately
	})
}

func registerNotificationRoutes(v1 fiber.Router, authMW fiber.Handler, svc notifSvc.NotificationService) {
	notifs := v1.Group("/notifications", authMW)
	notifs.Get("/", func(c *fiber.Ctx) error {
		notifs, err := svc.List(c.UserContext(), middleware.GetUserID(c), c.QueryInt("limit", 20), c.Query("cursor"))
		if err != nil {
			return response.Err(c, err)
		}
		return response.Success(c, notifs)
	})
	notifs.Post("/read", func(c *fiber.Ctx) error {
		var body struct {
			IDs []string `json:"ids"`
		}
		if err := c.BodyParser(&body); err != nil {
			return response.Err(c, apperrors.New(apperrors.ErrCodeBadRequest, "Invalid body"))
		}
		if err := svc.MarkRead(c.UserContext(), middleware.GetUserID(c), body.IDs); err != nil {
			return response.Err(c, err)
		}
		return response.NoContent(c)
	})
}

func parsProductFilter(c *fiber.Ctx) productDomain.ProductFilter {
	limit := c.QueryInt("limit", 20)
	return productDomain.ProductFilter{
		CategoryID: c.Query("category_id"),
		Search:     c.Query("search"),
		SortBy:     c.Query("sort_by"),
		Cursor:     c.Query("cursor"),
		Limit:      limit,
	}
}
