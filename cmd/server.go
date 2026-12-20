package cmd

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/b1ug/nb1/config"
	"github.com/b1ug/nb1/internal/appconfig"
	"github.com/b1ug/nb1/internal/control"
	"github.com/b1ug/nb1/internal/devicebackend"
	"github.com/b1ug/nb1/internal/doctor"
	"github.com/b1ug/nb1/internal/httpapi"
	"github.com/b1ug/nb1/internal/ownership"
	"github.com/b1ug/nb1/internal/remoteaccess"
	"github.com/b1ug/nb1/internal/transporttrace"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var serverCmd = newServerCommand()

func newServerCommand() *cobra.Command {
	var listen, lockDir, libraryDir string
	var serials []string
	var shutdownTimeout time.Duration
	var transportTrace bool
	var jobCacheSize int
	var jobCacheTTL time.Duration
	command := &cobra.Command{
		Use: "server", Aliases: aliasesServer, Short: "Run the local blink(1) device daemon",
		Long:    "Keep explicitly selected devices open and serve the v1 HTTP API on loopback. Set server.remote.enabled to open a separate HTTPS listener with Bearer authentication for the device API and MCP. Set server.local_token_file to separately require Bearer authentication on the loopback API. API, CLI and agents share each device worker. Stop with Ctrl-C or SIGTERM; shutdown cancels jobs and turns devices off. No system service is installed.",
		Args:    cobra.NoArgs,
		Example: "  nb1 server --devices DEVICE_SERIAL\n  nb1 --device DEVICE_SERIAL server --listen " + appconfig.DefaultListen + "\n  nb1 server --devices DEVICE_SERIAL --port 8932",
		RunE: func(cmd *cobra.Command, _ []string) error {
			settings, _, err := applicationSettings(cmd)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("listen") {
				listen = settings.Server.Listen
			}
			address, err := serverAddress(cmd, listen)
			if err != nil {
				return err
			}
			if base := config.GetBaseURL(); base != "" && base != "/" {
				return fmt.Errorf("--base/base_url is not supported by the v1 API; use the root endpoint")
			}
			serials, err = configuredServerSerials(cmd, settings, serials)
			if err != nil {
				return err
			}
			defaultSerial, err := preferredSerial(cmd, settings)
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("job-cache-size") {
				jobCacheSize = settings.Jobs.TerminalLimit
			}
			if !cmd.Flags().Changed("job-cache-ttl") {
				jobCacheTTL = settings.Jobs.TerminalTTL
			}
			if jobCacheSize <= 0 || jobCacheTTL <= 0 {
				return fmt.Errorf("Job cache size and TTL must be positive")
			}
			if shutdownTimeout <= 0 {
				return fmt.Errorf("--shutdown-timeout must be positive")
			}
			if libraryDir == "" {
				libraryDir = settings.LibraryDir
			}
			if !filepath.IsAbs(libraryDir) {
				return fmt.Errorf("library directory must be an absolute path")
			}
			if lockDir == "" {
				lockDir, err = ownership.DefaultDir()
				if err != nil {
					return err
				}
			}
			if !filepath.IsAbs(lockDir) {
				return fmt.Errorf("ownership directory must be an absolute path")
			}
			// Bind first so a port conflict cannot open or reset hardware.
			listener, err := net.Listen("tcp", address)
			if err != nil {
				return err
			}
			if tcp, ok := listener.Addr().(*net.TCPAddr); !ok || !tcp.IP.IsLoopback() {
				listener.Close()
				return fmt.Errorf("daemon listener must bind a loopback address")
			}
			defer listener.Close()
			var localToken string
			if settings.Server.LocalTokenFile != "" {
				localToken, err = remoteaccess.LoadToken(settings.Server.LocalTokenFile)
				if err != nil {
					return fmt.Errorf("load local API token: %w", err)
				}
			}
			remote, err := bindRemote(settings.Server.Remote)
			if err != nil {
				return err
			}
			if remote != nil {
				defer remote.Close()
			}
			var recorder *transporttrace.Recorder
			driver := devicebackend.New(lockDir)
			if transportTrace {
				recorder = transporttrace.New()
				driver = devicebackend.NewWithTrace(lockDir, recorder)
			}
			engine, err := control.New(driver, control.Options{Serials: serials, ShutdownMode: "off", TerminalJobLimit: jobCacheSize, TerminalJobTTL: jobCacheTTL, PlaybackPolicy: settings.Playback})
			if err != nil {
				listener.Close()
				return err
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if recorder != nil {
				recorder.SetInstance(engine.Instance().DaemonInstanceID)
				transportTraceBuildStamp(recorder)
			}
			version := doctor.ReadBuild(false).Version(config.GitSummary)
			return serveRuntimeWithTrace(ctx, listener, engine, cmd.OutOrStdout(), shutdownTimeout, recorder, remote, localToken,
				httpapi.WithSequenceAPI(), httpapi.WithLibraryDirectory(libraryDir),
				httpapi.WithServiceVersion(version),
				httpapi.WithSequenceRouting(defaultSerial, settings.Server.DefaultDeviceFallback == "single_online", libraryDir))
		},
	}
	command.Flags().StringVar(&listen, "listen", appconfig.DefaultListen, "loopback host:port (port 0 chooses a free port)")
	command.Flags().StringSliceVar(&serials, "devices", nil, "comma-separated device serial numbers")
	command.Flags().StringVar(&lockDir, "lock-dir", os.Getenv("NB1_LOCK_DIR"), "shared ownership directory (NB1_LOCK_DIR or persistent per-user config)")
	command.Flags().StringVar(&libraryDir, "library-dir", os.Getenv("NB1_LIBRARY_DIR"), "local color and Pattern directory (NB1_LIBRARY_DIR or per-user config/nb1/library)")
	command.Flags().DurationVar(&shutdownTimeout, "shutdown-timeout", 10*time.Second, "maximum time to await graceful cleanup; does not cancel blocked native I/O")
	command.Flags().BoolVar(&transportTrace, "transport-trace", false, "opt-in bounded private native-attempt diagnostics in this daemon's log; no extra USB calls")
	command.Flags().IntVar(&jobCacheSize, "job-cache-size", appconfig.DefaultTerminalLimit, "maximum retained terminal Jobs; evict older records rather than reject new Jobs")
	command.Flags().DurationVar(&jobCacheTTL, "job-cache-ttl", appconfig.DefaultTerminalTTL, "maximum terminal Job retention since completion; LRU eviction and restart may remove records sooner")
	command.Flags().Uint32("port", config.DefaultPort, "compatibility flag for a loopback port; cannot be combined with --listen")
	command.Flags().String("base", "", "reserved legacy base URL; the v1 API uses the root endpoint")
	_ = viper.BindPFlag("port", command.Flags().Lookup("port"))
	_ = viper.BindPFlag("base_url", command.Flags().Lookup("base"))
	return command
}

func serverAddress(cmd *cobra.Command, listen string) (string, error) {
	if cmd.Flags().Changed("listen") && cmd.Flags().Changed("port") {
		return "", fmt.Errorf("choose either --listen or --port")
	}
	envValue, envPort := os.LookupEnv("NB1_PORT")
	if !cmd.Flags().Changed("listen") && (cmd.Flags().Changed("port") || (viper.InConfig("port") && !viper.InConfig("server.listen")) || envPort) {
		portValue := fmt.Sprint(viper.Get("port"))
		if cmd.Flags().Changed("port") {
			port, err := cmd.Flags().GetUint32("port")
			if err != nil {
				return "", err
			}
			portValue = strconv.FormatUint(uint64(port), 10)
		} else if envPort {
			portValue = envValue
		}
		port, err := strconv.ParseUint(portValue, 10, 16)
		if err != nil {
			return "", fmt.Errorf("configured port must be an integer between 0 and 65535")
		}
		listen = net.JoinHostPort("127.0.0.1", strconv.FormatUint(port, 10))
	}
	if err := validateLocalAddress(listen); err != nil {
		return "", err
	}
	return listen, nil
}

func validateLocalAddress(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid --listen address: %w", err)
	}
	ip := net.ParseIP(host)
	if !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("--listen must use a loopback IP or localhost")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("listen port must be between 0 and 65535")
	}
	return nil
}

func serveRuntime(parent context.Context, listener net.Listener, engine *control.Engine, output io.Writer, shutdownTimeout time.Duration, options ...httpapi.Option) error {
	return serveRuntimeWithTrace(parent, listener, engine, output, shutdownTimeout, nil, nil, "", options...)
}

func serveRuntimeWithTrace(parent context.Context, listener net.Listener, engine *control.Engine, output io.Writer, shutdownTimeout time.Duration, recorder *transporttrace.Recorder, remote *remoteListener, localToken string, options ...httpapi.Option) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	localOrigin := "http://" + listener.Addr().String()
	if localToken != "" {
		options = append(options, httpapi.WithLocalProtection(func(api http.Handler) http.Handler {
			return remoteaccess.ProtectLocal(localToken, api)
		}))
	}
	var localHandler http.Handler
	var remoteHTTP *http.Server
	if remote == nil {
		localHandler = httpapi.New(engine, options...)
	} else {
		local, server, closeTools, err := remote.servers(engine, localOrigin, localToken, options...)
		if err != nil {
			return err
		}
		defer closeTools()
		localHandler, remoteHTTP = local, server
	}
	if err := engine.Start(ctx); err != nil {
		if recorder != nil {
			recorder.Close()
		}
		listener.Close()
		return err
	}
	if recorder != nil {
		go func() { <-engine.Done(); recorder.Close() }()
	}
	server := &http.Server{Handler: localHandler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	servers := []*http.Server{server}
	served := make(chan error, 2)
	go func() { served <- server.Serve(listener) }()
	if remoteHTTP != nil {
		servers = append(servers, remoteHTTP)
		go func() { served <- remoteHTTP.ServeTLS(remote.Listener, "", "") }()
	}
	// Exactly two typed records are queued, even if the single log writer is
	// blocked or has failed. Capacity two means neither send waits on the sink.
	// The caller never joins the logger as part of native/lease cleanup.
	lifecycle := make(chan runtimeShutdownRecord, 2)
	defer close(lifecycle)
	cacheSize, cacheTTL := engine.SequenceJobLimits()
	startup := map[string]interface{}{"event": "daemon_listening", "url": localOrigin, "api_version": "v1", "devices": engine.Devices(), "job_cache": map[string]interface{}{"terminal_limit": cacheSize, "terminal_ttl": cacheTTL.String()}}
	if remote != nil {
		startup["remote_url"] = "https://" + remote.authority
	}
	logging := startRuntimeLoggingWithLifecycle(engine, output, startup, lifecycle, recorder)
	selected := waitRuntimeShutdown(parent, engine.Done(), served, logging.startupErrors)
	began := time.Now()
	instance := engine.Instance().DaemonInstanceID
	lifecycle <- selected.record(instance, "daemon_shutdown_trigger")
	cause := selected.cause
	stopCtx, stop := context.WithTimeout(context.Background(), shutdownTimeout)
	defer stop()
	httpErr := shutdownHTTPServers(stopCtx, servers...)
	if httpErr != nil && cause == nil {
		cause = httpErr
	}
	cancel()
	engineErr := engine.Close(stopCtx)
	if engineErr != nil {
		if cause != nil {
			cause = fmt.Errorf("%v; device cleanup: %w", cause, engineErr)
		} else {
			cause = fmt.Errorf("device cleanup: %w", engineErr)
		}
	}
	lifecycle <- selected.result(instance, began, httpErr, engineErr, cause, engine.Done())
	return cause
}

func init() { rootCmd.AddCommand(serverCmd) }
