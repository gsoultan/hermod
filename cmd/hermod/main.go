// Copyright (c) 2025 Gembit Soultan Shirazi. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Hermod-Proprietary
//
// Governed by the Hermod Proprietary License; see LICENSE for the terms.
// Every use, copy, change or distribution needs written permission.
// May not be sold, resold or sublicensed to any third party.
// Bundling it into a paid or hosted service for others is prohibited.
// It is proprietary and confidential to Gembit Soultan Shirazi.
// There is no warranty of any kind; it is provided "AS IS".

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/gsoultan/hermod"
	"github.com/gsoultan/hermod/internal/api"
	"github.com/gsoultan/hermod/internal/config"
	"github.com/gsoultan/hermod/internal/runtimetune"
	"github.com/gsoultan/hermod/internal/selfupdate/install"
	"github.com/gsoultan/hermod/internal/service"
	"github.com/gsoultan/hermod/internal/storage"
	"github.com/gsoultan/hermod/internal/version"
	_ "github.com/gsoultan/hermod/pkg/infra/mysqldriver"
	_ "github.com/gsoultan/hermod/pkg/infra/pgdriver"
	"github.com/joho/godotenv"

	_ "github.com/gsoultan/hermod/internal/engine/registry/nodes"
	"github.com/gsoultan/hermod/internal/engine/worker"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/advanced"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/ai"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/core"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/features"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/genai"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/genai/mimirask"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/genai/retrieve"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/geo"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/logic"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/lookup"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/ml"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/security"
	_ "github.com/gsoultan/hermod/pkg/comm/transformer/structure"
	"github.com/gsoultan/hermod/pkg/engine/telemetry"
	"github.com/gsoultan/hermod/pkg/security/crypto"
	_ "modernc.org/sqlite"
)

func main() {
	runtimetune.Apply()
	_ = godotenv.Load()
	_ = config.EnsureConfigDir()

	o := parseOptions()
	if o.versionFlag {
		fmt.Printf("hermod %s\n", version.Version)
		return
	}
	if o.checkUpdate || o.update || o.rollback {
		os.Exit(runUpdateCommand(o))
	}

	if o.buildUI || (o.mode != "worker" && o.serviceAction == "" && !api.IsUIEmbedded() && !config.IsUIBuilt() && config.CanBuildUI() && os.Getenv("HERMOD_ENV") != "production") {
		buildUIAndExit(o.mode)
	}

	// Count this start against a pending update, and roll back one that keeps
	// failing. Only for a start that runs Hermod: installing or stopping the
	// service is not a start of the new version.
	if o.serviceAction == "" || o.serviceAction == "run" {
		guardUpdate()
	}

	svcCfg := service.Config{
		Name:        "hermod",
		DisplayName: "Hermod Messaging System",
		Description: "Hermod is a high-performance messaging and workflow automation platform.",
		Arguments:   filterServiceArgs(os.Args),
	}

	var exitCode int
	if err := service.Manage(svcCfg, o.serviceAction, func(ctx context.Context) { exitCode = runApp(ctx, o) }); err != nil {
		log.Fatal(err)
	}
	// A listener that never came up must be reported to whatever supervises this
	// process, or a misconfigured deployment looks healthy forever.
	// An installed update asked for the process to stop gracefully and come
	// back as the new binary.
	if install.Requested() {
		restartIntoBinary(updateEnv().Exe)
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func buildUIAndExit(mode string) {
	if err := config.BuildUI(); err != nil {
		log.Fatalf("Failed to build UI: %v", err)
	}
	if mode == "build-only" {
		fmt.Println("UI build complete. Exiting due to build-only mode.")
		os.Exit(0)
	}
}

func filterServiceArgs(args []string) []string {
	var filtered []string
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-service=") || arg == "-service" || arg == "--service" {
			if arg == "-service" || arg == "--service" {
				i++
			}
			continue
		}
		filtered = append(filtered, arg)
	}
	return filtered
}

func runApp(svcCtx context.Context, o *Options) int {
	logger := telemetry.NewDefaultLogger()
	initMasterKey(o)

	if o.mode != "api" && o.mode != "worker" && o.mode != "standalone" {
		log.Fatalf("Invalid mode: %s", o.mode)
	}

	dbType, dbConn, logType, logConn := getStorageConfig(o)
	firstRun := !config.IsDBConfigured()
	fileKey := keepFileMasterKeyReadable(logger)

	// Say so when credentials are being encrypted with the built-in key. It is
	// a constant in published source, so "encrypted at rest" means nothing
	// against anyone who can read the database — and there is otherwise no
	// signal anywhere that no key was configured.
	if !firstRun && crypto.IsDefaultMasterKey() {
		logger.Warn("No crypto master key is configured, so stored credentials are " +
			"encrypted with the built-in default key and are readable by anyone with " +
			"the source. Set crypto_master_key in db_config.yaml, HERMOD_MASTER_KEY, " +
			"or rotate via PUT /api/config/crypto.")
	}

	var store, logStore storage.Storage
	if !isWorkerModeWithPlatform(o) && !firstRun {
		store = initPrimaryStorage(svcCtx, dbType, dbConn, logger)
		logStore = initLogStorage(svcCtx, logType, logConn, logger)
		if store != nil {
			moveOffFileMasterKey(svcCtx, store, fileKey, logger)
			if !masterKeyReadsTheData(svcCtx, store, logger) {
				return 1
			}
		}
	}

	reg, cfg := setupRegistry(store, logStore, logger, o)
	setupMLEngine(logger, reg)
	ctx, cancel := setupSignalHandler(svcCtx, logger, reg, store, logStore)
	defer cancel()
	runtimetune.StartScavenger(ctx)
	go confirmUpdate(ctx, logger)

	configured, userSetup := computeSetupStatus(ctx, store, config.IsDBConfigured())
	if isWorkerModeWithPlatform(o) {
		// A remote worker relies on the platform for its configuration, so it
		// has no local DB/config.yaml. Treat it as configured to allow startup.
		configured, userSetup = true, true
	}
	logSetupStatus(logger, configured, userSetup, o.port)

	wrk := setupWorker(ctx, cancel, o, reg, store, configured, userSetup)

	// If the install was already complete, wrk is running and this is unused.
	// On a first run it is how the API asks for a worker once setup has opened
	// a database — configured and userSetup are true by then, by definition.
	startWorker := func(s storage.Storage) *worker.Worker {
		return setupWorker(ctx, cancel, o, reg, s, true, true)
	}

	err := runServer(ctx, o, reg, store, logStore, cfg, wrk, startWorker, logger, configured, userSetup)

	logger.Info("Hermod shutdown complete")
	if err != nil {
		return 1
	}
	return 0
}

func initMasterKey(o *Options) {
	config.SetPinnedMasterKey(o.masterKey)
	if o.masterKey != "" {
		crypto.SetMasterKey(o.masterKey)
	} else if envKey := os.Getenv("HERMOD_MASTER_KEY"); envKey != "" {
		crypto.SetMasterKey(envKey)
	}
}

func isWorkerModeWithPlatform(o *Options) bool {
	return o.mode == "worker" && o.platformURL != ""
}

func getStorageConfig(o *Options) (string, string, string, string) {
	dbType, dbConn, logType, logConn := o.dbType, o.dbConn, o.logDBType, o.logDBConn
	if config.IsDBConfigured() {
		if cfg, err := config.LoadDBConfig(); err == nil {
			dbType, dbConn = cfg.Type, cfg.Conn
			if cfg.LogType != "" && logType == "" {
				logType = cfg.LogType
			}
			if cfg.LogConn != "" && logConn == "" {
				logConn = cfg.LogConn
			}
			if cfg.CryptoMasterKey != "" && o.masterKey == "" && os.Getenv("HERMOD_MASTER_KEY") == "" {
				crypto.SetMasterKey(cfg.CryptoMasterKey)
			}
		}
	}
	return dbType, dbConn, logType, logConn
}

func initPrimaryStorage(ctx context.Context, dbType, dbConn string, logger hermod.Logger) storage.Storage {
	logger.Info("Opening primary database ...", "type", dbType)
	store, err := initStorage(dbType, dbConn)
	if err != nil {
		logger.Error("Failed to initialize primary storage", "error", err)
		if store != nil {
			go retryInit(ctx, store, "primary", logger)
		}
	}
	return store
}

func initLogStorage(ctx context.Context, dbType, dbConn string, logger hermod.Logger) storage.Storage {
	if dbType == "" || dbConn == "" {
		return nil
	}
	logger.Info("Opening logging database ...", "type", dbType)
	store, err := initStorage(dbType, dbConn)
	if err != nil {
		logger.Error("Failed to initialize logging storage", "error", err)
		if store != nil {
			go retryInit(ctx, store, "logging", logger)
		}
	}
	return store
}

func setupSignalHandler(svcCtx context.Context, logger hermod.Logger, reg interface {
	StopAll()
	Close()
}, store, logStore storage.Storage) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(svcCtx)
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		select {
		case sig := <-sigChan:
			logger.Info("Received signal, shutting down gracefully...", "signal", sig)
		case <-svcCtx.Done():
			logger.Info("Service manager requested shutdown, shutting down gracefully...")
		case <-install.RestartRequested():
			logger.Info("Update installed, shutting down gracefully to restart into it...")
		}
		cancel()
		reg.StopAll()
		reg.Close()
		closeStorage(store)
		closeStorage(logStore)
	}()
	return ctx, cancel
}

func closeStorage(s storage.Storage) {
	if s == nil {
		return
	}
	if closer, ok := s.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
}

func logSetupStatus(logger hermod.Logger, configured, userSetup bool, port int) {
	if !configured || !userSetup {
		urls := localSetupURLs(port)
		logger.Info("First-time setup detected. Starting API only. Open setup from another machine at one of setup_urls; "+
			"on a cloud server use its public address and allow the port in its firewall or security group.",
			"setup_url", urls[0], "setup_urls", strings.Join(urls, ", "))
	}
}
