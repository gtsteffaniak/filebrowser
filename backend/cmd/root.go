package cmd

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/fileutils"
	"github.com/gtsteffaniak/filebrowser/backend/internal/analytics"
	"github.com/gtsteffaniak/filebrowser/backend/internal/app"
	"github.com/gtsteffaniak/filebrowser/backend/internal/groupfolders"
	"github.com/gtsteffaniak/filebrowser/backend/internal/icons"
	"github.com/gtsteffaniak/filebrowser/backend/internal/preview"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/transcoding"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/internal/version"
	"github.com/gtsteffaniak/filebrowser/backend/internal/web"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/filebrowser/backend/swagger/docs"
	"github.com/gtsteffaniak/go-logger/logger"
	"github.com/swaggo/swag"
)

var runtimeApp *app.App

func initializeDatabase(configFile string, cliMode bool) bool {
	if cliMode {
		settings.InitializeCLI(configFile)
	} else {
		settings.Initialize(configFile)
	}

	if err := validateDatabasePaths(); err != nil {
		logger.Fatalf("%v", err)
	}

	if checkMigrationNeeded() {
		logger.Info("Old database detected, starting migration...")
		err := migrateFromBoltToSQLite()
		if err != nil {
			logger.Fatalf("Migration failed: %v", err)
		}
	}

	store, existingDb, err := state.Open(settings.Config.Server.DatabaseV2.Path)
	if err != nil {
		logger.Fatalf("could not initialize state: %v", err)
	}
	// state.Open applies persisted media settings, so initialize ffmpeg once here
	// (before wiring, which reads Env.FFmpegAvailable) instead of during config
	// load, which would run the multi-second hardware codec probe twice.
	if !cliMode {
		settings.InitFFmpeg()
	}
	runtimeApp, err = app.WireServices(store)
	if err != nil {
		logger.Fatalf("could not wire services: %v", err)
	}
	return existingDb
}

func StartFilebrowser() {
	keepGoing, dbExists := runCLI()
	if !keepGoing {
		return
	}
	database := fmt.Sprintf("Using existing database  : %v", settings.Config.Server.DatabaseV2.Path)
	if !dbExists {
		database = fmt.Sprintf("Creating new database    : %v", settings.Config.Server.DatabaseV2.Path)
	}
	if !settings.Config.Server.DisableUpdateCheck {
		info, _ := utils.CheckForUpdates()
		if info.LatestVersion != "" {
			logger.Infof("A new version is available: %s (current: %s)", info.LatestVersion, info.CurrentVersion)
			logger.Infof("Release notes: %s", info.ReleaseNotes)
		}
		go utils.StartCheckForUpdates()
	}

	// Create context and channels for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	signalChan := make(chan os.Signal, 1)
	signal.Notify(signalChan, syscall.SIGINT, syscall.SIGTERM)

	done := make(chan struct{})             // Signals server has stopped
	shutdownComplete := make(chan struct{}) // Signals shutdown process is complete

	err := utils.SetInvalidPasswordHash()
	if err != nil {
		logger.Fatalf("Failed to set security hash: %v", err)
	}

	sourceList := []string{}
	for path, source := range settings.Config.Server.SourceMap {
		sourceList = append(sourceList, fmt.Sprintf("%v: %v", source.Name, path))
	}
	logger.Infof("Initializing FileBrowser Quantum (%v)", version.Version)
	logger.Infof("Using Config file        : %v", configPath)
	logger.Infof("Auth Methods             : %v", settings.Config.Auth.AuthMethods)
	logger.Info(database)
	logger.Infof("Sources                  : %v", sourceList)
	logger.Debugf("Using Embedded FS        : %v", settings.Env.EmbeddedFs)
	walModeStr := "OFF"
	if settings.Config.Server.IndexSqlConfig.WalMode {
		walModeStr = "WAL"
	}
	logger.Infof("SQL Journal Mode         : %v", walModeStr)
	if settings.Config.Server.CacheDirCleanup {
		logger.Debugf("clearing cache dir: %s", settings.Config.Server.CacheDir)
		fileutils.ClearCacheDir(settings.Config.Server.CacheDir)
	}
	serverConfig := settings.Config.Server
	swagInfo := docs.SwaggerInfo
	swagInfo.BasePath = settings.Config.Http.BaseURL
	swag.Register(docs.SwaggerInfo.InstanceName(), swagInfo)
	// initialize indexing and schedule indexing ever n minutes (default 5)
	if len(settings.Config.Server.SourceMap) == 0 {
		logger.Fatal("No sources configured, exiting...")
	}

	// Initialize shared index database before starting HTTP service
	isNewDb, err := indexing.InitializeIndexDB()
	if err != nil {
		logger.Fatalf("Failed to initialize index database: %v", err)
	}

	// Index metadata persistence is wired from app.WireServices during initializeDatabase.
	if isNewDb {
		if err := state.ResetAllIndexComplexities(); err != nil {
			logger.Errorf("Failed to reset index complexities: %v", err)
		}
	}

	for _, source := range settings.Config.Server.SourceMap {
		// Initialize installs the index synchronously and starts scanning in a goroutine.
		indexing.Initialize(source, false, isNewDb)
	}
	if err := groupfolders.ReconcileStartup(settings.Config); err != nil {
		logger.Errorf("group folders startup reconciliation completed with errors: %v", err)
	}
	analytics.StartReporter()
	validateUserInfo(!dbExists)
	validateOfficeIntegration()
	validateAccessRules()
	validateShareInfo()
	// Start the rootCMD in a goroutine
	go func() {
		if err := rootCMD(ctx, &serverConfig, runtimeApp, shutdownComplete); err != nil {
			logger.Fatalf("Error starting filebrowser: %v", err)
		}
		close(done) // Signal that the server has stopped
	}()
	// Wait for a shutdown signal or the server to stop
	select {
	case <-signalChan:
		logger.Info("Received shutdown signal. Shutting down gracefully...")
		cancel() // Trigger context cancellation
	case <-done:
		logger.Info("Server stopped unexpectedly. Shutting down...")
	}

	// Stop all indexing scanners before closing the database
	indexing.StopAllScanners()

	// Give scanners a moment to finish their current scan operations
	time.Sleep(100 * time.Millisecond)

	// cleanup temp databases
	indexDB := indexing.GetIndexDB()
	if indexDB != nil {
		indexDB.Close()
	}
	if settings.Config.Server.CacheDirCleanup {
		logger.Debugf("clearing cache dir: %s", settings.Config.Server.CacheDir)
		fileutils.ClearCacheDir(settings.Config.Server.CacheDir)
	}
	<-shutdownComplete
	if transcodeMgr := transcoding.Default(); transcodeMgr != nil {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := transcodeMgr.Close(shutdownCtx); err != nil {
			logger.Warningf("transcode shutdown: %v", err)
		}
		shutdownCancel()
	}
	if err := fileutils.ClearDirectoryContents(settings.DownloadCacheDir()); err != nil {
		logger.Warningf("failed to clear download spool on shutdown: %v", err)
	}
	logger.Info("Shutdown complete.")
}

func rootCMD(ctx context.Context, serverConfig *settings.Server, a *app.App, shutdownComplete chan struct{}) error {
	if serverConfig.NumImageProcessors < 1 {
		logger.Fatal("Image resize workers count could not be < 1")
	}
	cacheDir := settings.Config.Server.CacheDir
	numWorkers := settings.Config.Server.NumImageProcessors

	// Initialize asset filesystem before starting services
	if !settings.Env.IsDevMode && web.EmbeddedFrontendAvailable() {
		embeddedAssets := web.GetEmbeddedAssets()
		subAssets, err := fs.Sub(embeddedAssets, "dist")
		if err != nil {
			logger.Fatalf("Failed to create sub filesystem: %v", err)
		}
		settings.Env.EmbeddedFs = true
		fileutils.InitAssetFS(subAssets, true, false)
	} else {
		settings.Env.EmbeddedFs = false
		fileutils.InitAssetFS(nil, false, settings.Env.IsDevMode)
	}

	// Start preview service
	err := preview.StartPreviewGenerator(numWorkers, cacheDir)
	if err != nil {
		logger.Fatalf("Error starting preview service: %v", err)
	}
	// Generate PWA icons after preview service is initialized
	if err := icons.GeneratePWAIcons(); err != nil {
		logger.Warningf("Failed to generate PWA icons: %v", err)
	}

	// Initialize PWA manifest after icons are generated
	icons.InitializePWAManifest()

	web.StartHttp(ctx, web.Deps{
		Store: a.Store,
		Files: a.Files,
		Auth:  a.Auth,
	}, shutdownComplete)
	return nil
}
