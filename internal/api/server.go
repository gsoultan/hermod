// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package api

import (
	"context"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	httppprof "net/http/pprof"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gsoultan/hermod/internal/advisor/cdcwatch"
	advisorhttp "github.com/gsoultan/hermod/internal/advisor/transport/http"
	"github.com/gsoultan/hermod/internal/agenthub"
	agenthttp "github.com/gsoultan/hermod/internal/agenthub/transport/http"
	agenttunnel "github.com/gsoultan/hermod/internal/agenthub/transport/tunnel"
	"github.com/gsoultan/hermod/internal/ai"
	aibudgethttp "github.com/gsoultan/hermod/internal/aibudget/transport/http"
	aiconnectionhttp "github.com/gsoultan/hermod/internal/aiconnection/transport/http"
	"github.com/gsoultan/hermod/internal/api/handlers"
	approvalhttp "github.com/gsoultan/hermod/internal/approval/transport/http"
	authhttp "github.com/gsoultan/hermod/internal/auth/transport/http"
	chathttp "github.com/gsoultan/hermod/internal/chat/transport/http"
	"github.com/gsoultan/hermod/internal/config"
	dashboardhttp "github.com/gsoultan/hermod/internal/dashboard/transport/http"
	deadletterhttp "github.com/gsoultan/hermod/internal/deadletter/transport/http"
	"github.com/gsoultan/hermod/internal/engine/registry"
	"github.com/gsoultan/hermod/internal/environment"
	envhttp "github.com/gsoultan/hermod/internal/environment/transport/http"
	executionshttp "github.com/gsoultan/hermod/internal/executions/transport/http"
	fileshttp "github.com/gsoultan/hermod/internal/files/transport/http"
	formshttp "github.com/gsoultan/hermod/internal/forms/transport/http"
	infrahttp "github.com/gsoultan/hermod/internal/infra/transport/http"
	lineagehttp "github.com/gsoultan/hermod/internal/lineage/transport/http"
	logshttp "github.com/gsoultan/hermod/internal/logs/transport/http"
	marketplacehttp "github.com/gsoultan/hermod/internal/marketplace/transport/http"
	mcphttp "github.com/gsoultan/hermod/internal/mcpserver/transport/http"
	"github.com/gsoultan/hermod/internal/ml"
	mlgrpc "github.com/gsoultan/hermod/internal/ml/transport/grpc"
	mlhttp "github.com/gsoultan/hermod/internal/ml/transport/http"
	schemahttp "github.com/gsoultan/hermod/internal/schema/transport/http"
	selfhealhttp "github.com/gsoultan/hermod/internal/selfheal/transport/http"
	"github.com/gsoultan/hermod/internal/selfupdate"
	updateshttp "github.com/gsoultan/hermod/internal/selfupdate/transport/http"
	sinkhttp "github.com/gsoultan/hermod/internal/sink/transport/http"
	sourcehttp "github.com/gsoultan/hermod/internal/source/transport/http"
	ssehttp "github.com/gsoultan/hermod/internal/sse/transport/http"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/internal/version"
	webhookshttp "github.com/gsoultan/hermod/internal/webhooks/transport/http"
	workerhttp "github.com/gsoultan/hermod/internal/worker/transport/http"
	builderhttp "github.com/gsoultan/hermod/internal/workflow/builder/transport/http"
	workflowhttp "github.com/gsoultan/hermod/internal/workflow/transport/http"
	workflowerrorshttp "github.com/gsoultan/hermod/internal/workflowerrors/transport/http"
	wshttp "github.com/gsoultan/hermod/internal/ws/transport/http"
	agentpb "github.com/gsoultan/hermod/pkg/agent/proto"
	grpcsource "github.com/gsoultan/hermod/pkg/comm/source/grpc"
	"github.com/gsoultan/hermod/pkg/comm/source/grpc/proto"
	zktecosource "github.com/gsoultan/hermod/pkg/comm/source/zkteco"
	"github.com/gsoultan/hermod/pkg/infra/filestorage"
	mlproto "github.com/gsoultan/hermod/pkg/ml/proto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	googlegrpc "google.golang.org/grpc"
	// hermod-agent started with -compress gzips its stream; the server
	// must be able to read it. Linked anyway today, named so it stays so.
	_ "google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/keepalive"
)

//go:embed all:static
var staticFS embed.FS

// IsUIEmbedded checks if the UI assets are embedded in the binary.
func IsUIEmbedded() bool {
	_, err := staticFS.ReadFile("static/index.html")
	return err == nil
}

// Server is the HTTP API server for Hermod.
// It wires routing, middleware, and access to the storage and engine registry.
// environmentWatchInterval is how often deploys inside their auto-rollback
// window are checked.
const environmentWatchInterval = 30 * time.Second

type Server struct {
	Handler    *handlers.Handler
	GrpcServer *googlegrpc.Server

	// stopBackups ends the scheduled-backup writer. Nil when no backup
	// directory is configured, which is the default.
	stopBackups func()

	// environments links this instance to the ones it promotes workflows to
	// and from. Routes builds it when NewServer did not.
	environments     *environment.Service
	stopEnvironments func()

	// cdcWatch looks for change logs on source databases that nobody reads
	// and warns before they fill the disk. It only reads.
	cdcWatch     *cdcwatch.Watcher
	stopCDCWatch func()

	// updater checks for and installs Hermod releases. Nil in a server built
	// without one (tests, tools), where the update routes answer 503.
	updater *selfupdate.Service

	// agentTunnel accepts hermod-agent's gRPC stream inside a WebSocket on
	// the HTTP port, for agents that reach Hermod only over HTTP (Cloudflare
	// Tunnel, proxies). StartGRPC serves it alongside the gRPC port.
	agentTunnelOnce sync.Once
	agentTunnel     *agenttunnel.Listener
}

// tunnel is the agent tunnel's listener, made on first use: Routes and
// StartGRPC both need it, in either order.
func (s *Server) tunnel() *agenttunnel.Listener {
	s.agentTunnelOnce.Do(func() { s.agentTunnel = agenttunnel.NewListener(0) })
	return s.agentTunnel
}

// SetUpdater attaches the self-updater whose routes Routes mounts.
func (s *Server) SetUpdater(u *selfupdate.Service) { s.updater = u }

// PreUpdateBackup is what is backed up before an update: a copy of a SQLite
// database in the config folder, and the scheduled configuration backup
// when backup.directory is set.
func (s *Server) PreUpdateBackup() selfupdate.PreUpdateBackup {
	b := selfupdate.PreUpdateBackup{Dir: filepath.Join(config.GetConfigDir(), "backups")}
	if s.Handler.Storage != nil {
		b.DB = s.Handler.Storage
	}
	if cfg := s.Handler.Config; cfg != nil && strings.TrimSpace(cfg.Backup.Directory) != "" {
		b.AppBackupDir = cfg.Backup.Directory
		b.AppBackup = func(ctx context.Context) (string, error) {
			return infrahttp.NewInfraHandler(s.Handler).WriteBackup(ctx, infrahttp.BackupSchedule{
				Directory: cfg.Backup.Directory,
				Retention: cfg.Backup.Retention,
			})
		}
	}
	return b
}

// NewServer constructs a new Server with the provided engine registry and storage backend.
func NewServer(registry *registry.Registry, store storage.Storage, cfg *config.Config, configPath string, aiSvc *ai.SelfHealingService, ls ...storage.Storage) *Server {
	var logStore storage.Storage
	if len(ls) > 0 {
		logStore = ls[0]
	}
	if logStore == nil {
		logStore = store
	}
	// The server keeps no storage of its own. The handler's is the one setup
	// and a database switch replace, and a second copy here went stale.
	s := &Server{}
	s.Handler = &handlers.Handler{
		Storage:       store,
		LogStorage:    logStore,
		Registry:      registry,
		AI:            aiSvc,
		Config:        cfg,
		ConfigPath:    configPath,
		RateLimitQuit: make(chan struct{}),
	}
	// Keep the revocation list in step with other instances and bounded. A
	// revoker nobody refreshes only ever holds what this instance revoked.
	s.Handler.StartSessionRevocation(context.Background())

	// Watch promotions deployed here, and roll back the ones that fail
	// within their window when the rules ask for it.
	s.environments = envhttp.NewService(s.Handler, environment.NewHTTPRemote())
	s.Handler.VHostRenamed = s.environments.VHostRenamed
	watchCtx, stopWatch := context.WithCancel(context.Background())
	s.stopEnvironments = stopWatch
	go s.environments.Watch(watchCtx, environmentWatchInterval)

	s.startCDCWatch()

	// Scheduled backups, when a destination is configured. There is no default
	// directory: a backup carries every credential in the deployment in
	// plaintext, so writing one unattended is something an operator asks for
	// rather than something that starts happening on upgrade.
	if cfg != nil && strings.TrimSpace(cfg.Backup.Directory) != "" {
		schedule := infrahttp.BackupSchedule{
			Directory: cfg.Backup.Directory,
			Retention: cfg.Backup.Retention,
		}
		if raw := strings.TrimSpace(cfg.Backup.Interval); raw != "" {
			if d, err := time.ParseDuration(raw); err == nil && d > 0 {
				schedule.Interval = d
			} else {
				log.Printf("Scheduled backups: interval %q is not a duration; using the default", raw)
			}
		}
		s.stopBackups = infrahttp.NewInfraHandler(s.Handler).
			StartScheduledBackups(context.Background(), schedule)
	}

	// Initialize file storage from config; fallback to local uploads dir
	if cfg != nil {
		if fstorage, err := filestorage.NewStorage(context.Background(), cfg.FileStorage); err == nil {
			s.Handler.FileStorage = fstorage
		} else {
			if lfs, lerr := filestorage.NewLocalStorage("uploads"); lerr == nil {
				s.Handler.FileStorage = lfs
			}
		}
	} else {
		if lfs, _ := filestorage.NewLocalStorage("uploads"); lfs != nil {
			s.Handler.FileStorage = lfs
		}
	}
	return s
}

// maintenance logic moved to maintenance.go

// updateCryptoMasterKey sets or rotates the crypto master key stored in db_config.yaml (Admin only).
// The provided key must be at least 16 characters. This endpoint does not return the key.

// SetWorker sets the worker updater for the handler.
func (s *Server) SetWorker(w handlers.WorkerUpdater) {
	s.Handler.SetWorker(w)
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	infraH := infrahttp.NewInfraHandler(s.Handler)
	workflowH := workflowhttp.NewWorkflowHandler(s.Handler)
	executionsH := executionshttp.NewExecutionsHandler(s.Handler)
	insightsH := advisorhttp.NewInsightsHandler(s.Handler)
	diagnosisH := advisorhttp.NewDiagnosisHandler(s.Handler)
	preflightH := advisorhttp.NewPreflightHandler(s.Handler)
	cdcWatchH := advisorhttp.NewCDCWatchHandler(s.Handler, s.cdcWatch)
	speedCheckH := advisorhttp.NewSpeedCheckHandler(s.Handler)
	sourceH := sourcehttp.NewSourceHandler(s.Handler)
	sinkH := sinkhttp.NewSinkHandler(s.Handler)
	approvalH := approvalhttp.NewApprovalHandler(s.Handler)
	authH := authhttp.NewAuthHandler(s.Handler)
	schemaH := schemahttp.NewSchemaHandler(s.Handler)
	marketplaceH := marketplacehttp.NewMarketplaceHandler(s.Handler)
	logsH := logshttp.NewLogHandler(s.Handler)
	dashboardH := dashboardhttp.NewDashboardHandler(s.Handler)
	sseH := ssehttp.NewSSEHandler(s.Handler)
	wsH := wshttp.NewWSHandler(s.Handler)
	formsH := formshttp.NewFormHandler(s.Handler)
	filesH := fileshttp.NewFileHandler(s.Handler)
	webhooksH := webhookshttp.NewWebhookHandler(s.Handler)
	chatH := chathttp.NewChatHandler(s.Handler)
	workerH := workerhttp.NewWorkerHandler(s.Handler)
	mcpH := mcphttp.NewMCPHandler(s.Handler)
	builderH := builderhttp.NewBuilderHandler(s.Handler)
	proposalH := selfhealhttp.NewProposalHandler(s.Handler)
	mlH := mlhttp.NewHandler(s.Handler)
	aiBudgetH := aibudgethttp.NewHandler(s.Handler)
	aiConnectionH := aiconnectionhttp.NewHandler(s.Handler)
	agentH := agenthttp.NewHandler(s.Handler, agenthub.Default)
	deadLetterH := deadletterhttp.NewHandler(s.Handler)
	workflowErrorsH := workflowerrorshttp.NewHandler(s.Handler)
	lineageH := lineagehttp.NewHandler(s.Handler)
	if s.environments == nil {
		s.environments = envhttp.NewService(s.Handler, environment.NewHTTPRemote())
		s.Handler.VHostRenamed = s.environments.VHostRenamed
	}
	environmentH := envhttp.NewHandler(s.Handler, s.environments)
	updatesH := updateshttp.NewHandler(s.Handler, s.updater)

	// Health endpoints (unauthenticated; used by Kubernetes and load balancers)
	mux.HandleFunc("GET /healthz", infraH.HandleLiveness)
	mux.HandleFunc("GET /livez", infraH.HandleLiveness)
	mux.HandleFunc("GET /readyz", infraH.HandleReadiness)
	mux.HandleFunc("GET /api/version", infraH.HandleVersion)

	// Optional pprof endpoints guarded by env var
	if os.Getenv("HERMOD_PPROF") == "true" {
		mux.HandleFunc("/debug/pprof/", httppprof.Index)
		mux.HandleFunc("/debug/pprof/cmdline", httppprof.Cmdline)
		mux.HandleFunc("/debug/pprof/profile", httppprof.Profile)
		mux.HandleFunc("/debug/pprof/symbol", httppprof.Symbol)
		mux.HandleFunc("/debug/pprof/trace", httppprof.Trace)
	}

	workflowH.RegisterWorkflowRoutes(mux)
	executionsH.RegisterExecutionRoutes(mux)
	insightsH.RegisterInsightsRoutes(mux)
	diagnosisH.RegisterDiagnosisRoutes(mux)
	preflightH.RegisterPreflightRoutes(mux)
	cdcWatchH.RegisterCDCWatchRoutes(mux)
	speedCheckH.RegisterSpeedCheckRoutes(mux)
	sourceH.RegisterSourceRoutes(mux)
	sinkH.RegisterSinkRoutes(mux)
	approvalH.RegisterApprovalRoutes(mux)
	deadLetterH.RegisterRoutes(mux)
	workflowErrorsH.RegisterRoutes(mux)
	authH.RegisterAuthRoutes(mux)
	infraH.RegisterInfrastructureRoutes(mux)
	schemaH.RegisterSchemaRoutes(mux)
	marketplaceH.RegisterMarketplaceRoutes(mux)
	logsH.RegisterLogRoutes(mux)
	dashboardH.RegisterDashboardRoutes(mux)
	sseH.RegisterSSERoutes(mux)
	wsH.RegisterWSRoutes(mux)
	formsH.RegisterFormRoutes(mux)
	filesH.RegisterFileRoutes(mux)
	webhooksH.RegisterWebhookRoutes(mux)
	chatH.RegisterChatRoutes(mux)
	workerH.RegisterWorkerRoutes(mux)
	mcpH.RegisterMCPRoutes(mux)
	builderH.RegisterBuilderRoutes(mux)
	proposalH.RegisterProposalRoutes(mux)
	mlH.RegisterRoutes(mux)
	aiBudgetH.RegisterRoutes(mux)
	aiConnectionH.RegisterRoutes(mux)
	agentH.RegisterRoutes(mux)
	// The agent's token is checked inside, by AgentService, as it is on the
	// gRPC port; AuthMiddleware lets this path through for that reason.
	mux.Handle("GET /api/agent-tunnel", s.tunnel()) // agentwire.Path; a literal so the route contract can see it
	lineageH.RegisterRoutes(mux)
	environmentH.RegisterRoutes(mux)
	updatesH.RegisterRoutes(mux)

	mux.HandleFunc("POST /api/graphql/{path...}", webhooksH.HandleGraphQL)

	// ZKTeco clocks in ADMS (push) mode call these fixed paths; a clock is
	// accepted only while a zkteco_adms source lists its serial number.
	mux.Handle("/iclock/", zktecosource.Default)

	mux.Handle("/metrics", promhttp.Handler())

	// Static files
	var static http.FileSystem
	_, diskErr := os.Stat("internal/api/static/index.html")
	useDisk := serveUIFromDisk(os.Getenv("HERMOD_DEV"), IsUIEmbedded(), diskErr == nil)

	if useDisk {
		fmt.Println("Serving static assets from disk: internal/api/static")
		static = http.Dir("internal/api/static")
	} else {
		fmt.Println("Serving static assets from embedded filesystem")
		sub, err := fs.Sub(staticFS, "static")
		if err != nil {
			fmt.Printf("Warning: failed to create sub-filesystem for static assets: %v\n", err)
			return mux
		}
		static = http.FS(sub)
	}
	fileServer := http.FileServer(static)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Check if the file exists in the static FS
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}

		// On first-time setup, redirect any HTML request to /setup (except the setup page itself)
		if s.Handler.IsFirstRun(r.Context()) {
			if s.Handler.WantsHTML(r) && path != "setup" && path != "setup/" && !strings.HasPrefix(path, "api/") {
				http.Redirect(w, r, "/setup", http.StatusFound)
				return
			}
		} else {
			// If already configured, don't allow access to /setup
			if (path == "setup" || path == "setup/") && s.Handler.WantsHTML(r) {
				http.Redirect(w, r, "/", http.StatusFound)
				return
			}
		}

		f, err := static.Open(path)
		if err == nil {
			stat, err := f.Stat()
			f.Close()
			if err == nil && !stat.IsDir() {
				// Content-hashed bundles can be cached forever; everything else
				// must revalidate so a deploy is picked up immediately.
				w.Header().Set("Cache-Control", cacheControlForPath(path))

				// Check for Brotli compression support
				if strings.Contains(r.Header.Get("Accept-Encoding"), "br") {
					brPath := path + ".br"
					if brF, err := static.Open(brPath); err == nil {
						brStat, err := brF.Stat()
						if err == nil && !brStat.IsDir() {
							// Found Brotli version!
							defer brF.Close()
							if ctype := mime.TypeByExtension(filepath.Ext(path)); ctype != "" {
								w.Header().Set("Content-Type", ctype)
							}
							w.Header().Set("Content-Encoding", "br")
							w.Header().Set("Vary", "Accept-Encoding")
							http.ServeContent(w, r, path, brStat.ModTime(), brF.(io.ReadSeeker))
							return
						}
						brF.Close()
					}
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		// A missing file is a 404, not index.html: see servesIndexForMissingPath.
		if !servesIndexForMissingPath(path) {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}

		// If not found and not an API request, serve index.html for SPA routing
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			// Serve index.html for SPA routing
			f, err := static.Open("index.html")
			if err == nil {
				stat, err := f.Stat()
				if err == nil && !stat.IsDir() {
					// index.html names the hashed bundles, so it must never be
					// cached: a stale copy would pin the user to an old app
					// whose chunks may no longer exist after a deploy.
					w.Header().Set("Cache-Control", cacheControlForPath("index.html"))

					// Check for Brotli compression support for SPA root
					if strings.Contains(r.Header.Get("Accept-Encoding"), "br") {
						brPath := "index.html.br"
						if brF, err := static.Open(brPath); err == nil {
							brStat, err := brF.Stat()
							if err == nil && !brStat.IsDir() {
								defer brF.Close()
								w.Header().Set("Content-Type", "text/html; charset=utf-8")
								w.Header().Set("Content-Encoding", "br")
								w.Header().Set("Vary", "Accept-Encoding")
								http.ServeContent(w, r, "index.html", brStat.ModTime(), brF.(io.ReadSeeker))
								return
							}
							brF.Close()
						}
					}
				}
				f.Close()
				r.URL.Path = "/"
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprintf(w, "404 Not Found: %s %s", r.Method, r.URL.Path)
	})

	// Order: security headers -> CORS -> recover -> body limit -> store-guard -> auth -> handlers
	return s.Handler.SecurityHeadersMiddleware(
		s.Handler.CorsMiddleware(
			s.Handler.RecoverMiddleware(
				s.Handler.BodyLimitMiddleware(
					s.Handler.StoreGuardMiddleware(
						s.Handler.AuthMiddleware(mux),
					),
				),
			),
		),
	)
}

// gRPC server limits. Named so the reasoning sits with the numbers.
const (
	// A generous ceiling rather than a tuning target: enough that no real
	// producer meets it, low enough that one client cannot exhaust the
	// process. gRPC's own default is unlimited.
	maxConcurrentStreams = 1000

	// gRPC's default, stated explicitly.
	maxRecvMsgSize = 4 * 1024 * 1024

	// Idle connections are reclaimed; active streams are not affected.
	grpcMaxConnectionIdle = 15 * time.Minute

	// How long the server waits before probing a quiet connection, and how
	// long it waits for the answer.
	grpcKeepaliveTime    = 2 * time.Minute
	grpcKeepaliveTimeout = 20 * time.Second

	// The floor on how often a client may ping. Generous on purpose: this
	// guards against a flood, and a legitimate client pinging every minute is
	// well inside it. PermitWithoutStream stays true because an idle producer
	// holding a connection open between batches is normal here.
	grpcMinKeepaliveInterval = 30 * time.Second
)

func (s *Server) StartGRPC(addr string) error {
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := s.newGRPCServer()
	// Agents that tunnel over the HTTP port reach the same server.
	go func() { _ = srv.Serve(s.tunnel()) }()
	fmt.Printf("Starting Hermod gRPC server on %s...\n", addr)
	return srv.Serve(lis)
}

// newGRPCServer builds the ingress server and registers the source service on
// it. It is separate from StartGRPC so the server the process really runs can
// be served on an in-process listener by a test.
func (s *Server) newGRPCServer() *googlegrpc.Server {
	// Constructed with options, because grpc.NewServer() with none leaves the
	// same shape of exposure the HTTP server had: this port is EXPOSEd by the
	// Dockerfile, and the only authentication is a per-path API key checked
	// inside Publish, so anything before that is reachable unauthenticated.
	//
	// What is bounded here is what a client can consume without sending a
	// valid request. What is not bounded is how long a legitimate producer may
	// stay connected: this is a data ingestion endpoint, and MaxConnectionAge
	// would force periodic reconnects on exactly the long-lived streams it
	// exists to serve.
	s.GrpcServer = googlegrpc.NewServer(
		// Unlimited by default: one client could open streams until the
		// process ran out of memory.
		googlegrpc.MaxConcurrentStreams(maxConcurrentStreams),

		// Go's default is 4MB; stated so it is a decision, and so the number
		// sits next to the reason.
		googlegrpc.MaxRecvMsgSize(maxRecvMsgSize),

		// Reclaims connections that are doing nothing. Idle only — a stream
		// in progress is untouched.
		googlegrpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionIdle: grpcMaxConnectionIdle,
			Time:              grpcKeepaliveTime,
			Timeout:           grpcKeepaliveTimeout,
		}),

		// Without an enforcement policy a client may ping as fast as it likes,
		// which costs the server work per ping and nothing to send. MinTime
		// is deliberately generous: it is a floor against flooding, not a
		// tuning knob.
		googlegrpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             grpcMinKeepaliveInterval,
			PermitWithoutStream: true,
		}),
	)
	// The store is looked up per publish, not copied here. This runs at process
	// start, when a first run has no database yet; the store setup installs
	// later is the one holding the API keys.
	proto.RegisterSourceServiceServer(s.GrpcServer, &grpcsource.Server{StorageFunc: s.currentStorage})
	mlproto.RegisterInferenceServiceServer(s.GrpcServer, &mlgrpc.Server{ServiceFunc: s.mlService})
	// hermod-agent connects here. Its token is checked against the store
	// of the moment, as the API keys above are, and what it reads goes to
	// the Agent sources of the workflows running in this process.
	agenthub.Default.SetStore(func() any { return s.currentStorage() })
	// Agents started with -allow-update are offered this release when they
	// run an older one; a development build offers nothing.
	agenthub.Default.SetAgentRelease(version.Version)
	agentpb.RegisterAgentServiceServer(s.GrpcServer, agenthub.Default)
	return s.GrpcServer
}

// mlService is the ML service over the registry, so a model's token secret is
// read the way a workflow's is; before setup there is no registry, and the
// service reads the store alone.
func (s *Server) mlService() *ml.Service {
	if s.Handler.Registry != nil {
		return s.Handler.Registry.MLService()
	}
	return ml.NewService(func() any { return s.currentStorage() }, nil, nil)
}

// currentStorage returns the store the handler holds right now, which
// first-time setup and a database switch both replace while the server runs.
func (s *Server) currentStorage() storage.Storage {
	s.Handler.StoreMu.RLock()
	defer s.Handler.StoreMu.RUnlock()
	return s.Handler.Storage
}

func (s *Server) Stop() {
	if s.stopCDCWatch != nil {
		s.stopCDCWatch()
		s.stopCDCWatch = nil
	}
	if s.stopEnvironments != nil {
		s.stopEnvironments()
		s.stopEnvironments = nil
	}
	if s.stopBackups != nil {
		s.stopBackups()
		s.stopBackups = nil
	}
	if s.Handler != nil {
		s.Handler.StopSessionRevocation()
	}
	if s.GrpcServer != nil {
		s.GrpcServer.GracefulStop()
	}
}

// SetOnSetupComplete registers a callback invoked once first-run setup has
// opened the database. See Handler.OnSetupComplete for why this is a callback
// rather than something the handler does itself.
func (s *Server) SetOnSetupComplete(fn func(storage.Storage)) {
	s.Handler.OnSetupComplete = fn
}
