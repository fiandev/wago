package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/fiandev/wago/internal/app"
)

// Server bundles the chi router and Huma API so tests can inspect the OpenAPI document.
type Server struct {
	Router chi.Router
	API    huma.API
}

// NewRouter builds the chi + Huma HTTP router.
func NewRouter(a *app.App) *Server {
	r := chi.NewRouter()
	if a.Config.RateLimitEnabled {
		r.Use(rateLimitMiddleware(a.Config))
	}
	r.Use(chimw.RequestID)
	r.Use(chimw.Recoverer)
	r.Use(requestLogger(a.Logger))

	allowedOrigins := a.Config.CORSAllowedOrigins
	if len(allowedOrigins) == 0 {
		if a.Logger != nil {
			a.Logger.Warn("CORS_ALLOWED_ORIGINS not set; allowing requests from any origin")
		}
		allowedOrigins = []string{"*"}
	}
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: allowedOrigins,
		AllowedMethods: []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type", "X-Requested-With"},
		MaxAge:         300,
	}))

	// Unauthenticated probes and metrics.
	r.Get("/health", handleHealth)
	r.Get("/livez", handleHealth)
	r.Get("/readyz", handleReadyz(a))
	r.Handle("/metrics", a.Metrics.Handler())

	// /api/v1 (protected) and OpenAPI docs surface (exempt in isAuthExempt).
	apiRouter := chi.NewRouter()
	apiRouter.Use(authMiddleware(a))

	humaCfg := huma.DefaultConfig("WhatsApp REST API", a.Version)
	humaCfg.OpenAPIPath = "/api-docs/openapi"
	humaCfg.DocsPath = "/swagger-ui"
	humaCfg.SchemasPath = ""
	// Match Rust serde's default of ignoring unknown JSON fields (e.g. callers
	// forwarding a MediaPointer with mimetype/width/height to /media/download).
	humaCfg.AllowAdditionalPropertiesByDefault = true
	if a.Config.PublicBaseURL != "" {
		humaCfg.Servers = []*huma.Server{
			{URL: strings.TrimRight(a.Config.PublicBaseURL, "/")},
		}
	}
	if humaCfg.Components == nil {
		humaCfg.Components = &huma.Components{}
	}
	humaCfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearer_auth": {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "JWT",
			Description:  "Enter your Superadmin Token from server logs",
		},
	}

	api := humachi.New(apiRouter, humaCfg)

	info := newInfoProvider(a.Version)
	huma.Register(api, huma.Operation{
		OperationID: "get_info",
		Method:      http.MethodGet,
		Path:        "/api/v1/info",
		Summary:     "Server metadata and geolocation",
		Tags:        []string{"Info"},
		Security:    []map[string][]string{{"bearer_auth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*struct {
		Body ServerInfo
	}, error) {
		return &struct {
			Body ServerInfo
		}{Body: info.get(ctx)}, nil
	})

	registerTokenRoutes(api, a)
	registerSessionRoutes(api, a)
	registerWebhookRoutes(api, a)
	registerMessageRoutes(api, a)
	registerMediaRoutes(api, a)
	registerBlastRoutes(api, a)
	registerBlockingRoutes(api, a)
	registerChatRoutes(api, a)
	registerChatStateRoutes(api, a)
	registerDeferredWebRoutes(api, a)
	registerGroupRoutes(api, a)
	registerCommunityRoutes(api, a)
	registerContactRoutes(api, a)
	registerPresenceRoutes(api, a)
	registerPrivacyRoutes(api, a)
	registerProfileRoutes(api, a)
	registerNewsletterRoutes(api, a)
	registerStatusRoutes(api, a)
	registerLabelRoutes(api, a)
	registerOperationsRoutes(api, a)
	registerMexRoutes(api, a)
	registerStoreRoutes(api, a)
	registerPollRoutes(api, a)
	registerNATSRoutes(api, a)
	registerSchedulerRoutes(api, a)
	registerCloudRoutes(api, a)
	registerCloudRawRoutes(apiRouter, a)

	// Alias /openapi.json to Huma's /api-docs/openapi.json handler.
	r.Get("/openapi.json", func(w http.ResponseWriter, req *http.Request) {
		r2 := req.Clone(req.Context())
		r2.URL.Path = "/api-docs/openapi.json"
		apiRouter.ServeHTTP(w, r2)
	})

	// Mount apiRouter at root so Huma paths (/api/v1/...) match api/openapi.json verbatim.
	r.Mount("/", apiRouter)

	return &Server{
		Router: r,
		API:    api,
	}
}
