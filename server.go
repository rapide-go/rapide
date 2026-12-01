package rapide

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// ServerConfig holds HTTP server and shutdown timeout settings.
type ServerConfig struct {
	Addr              string        `env:"APP_ADDR" default:":8080"`
	ReadTimeout       time.Duration `env:"HTTP_READ_TIMEOUT" default:"10s"`
	ReadHeaderTimeout time.Duration `env:"HTTP_READ_HEADER_TIMEOUT" default:"5s"`
	WriteTimeout      time.Duration `env:"HTTP_WRITE_TIMEOUT" default:"30s"`
	IdleTimeout       time.Duration `env:"HTTP_IDLE_TIMEOUT" default:"120s"`
	ShutdownTimeout   time.Duration `env:"HTTP_SHUTDOWN_TIMEOUT" default:"15s"`
	MaxHeaderBytes    int           `env:"HTTP_MAX_HEADER_BYTES" default:"1048576"`
}

// DefaultServerConfig returns production-hardened HTTP server defaults.
func DefaultServerConfig() ServerConfig {
	return ServerConfig{
		Addr:              ":8080",
		ReadTimeout:       10 * time.Second,
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		ShutdownTimeout:   15 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

// ServerOption configures a Server.
type ServerOption func(*Server)

// WithLogger attaches a structured logger to the server lifecycle.
func WithLogger(logger *slog.Logger) ServerOption {
	return func(s *Server) {
		if logger != nil {
			s.logger = logger
		}
	}
}

// WithBackground registers a long-running background worker (e.g. queue, scheduler)
// that starts with the server and receives ctx cancellation on shutdown.
func WithBackground(name string, fn func(context.Context) error) ServerOption {
	return func(s *Server) {
		if fn != nil {
			s.workers = append(s.workers, namedWorker{name: name, fn: fn})
		}
	}
}

// WithCleanup registers a resource closer invoked in LIFO order during shutdown.
func WithCleanup(name string, fn func() error) ServerOption {
	return func(s *Server) {
		if fn != nil {
			s.cleanups = append(s.cleanups, namedCleanup{name: name, fn: fn})
		}
	}
}

type namedWorker struct {
	name string
	fn   func(context.Context) error
}

type namedCleanup struct {
	name string
	fn   func() error
}

// Server manages the HTTP server, background goroutines, graceful shutdown, and cleanup hooks.
type Server struct {
	cfg      ServerConfig
	httpSrv  *http.Server
	logger   *slog.Logger
	workers  []namedWorker
	cleanups []namedCleanup
}

// NewServer constructs a Server wrapping handler with production timeouts and lifecycle hooks.
func NewServer(cfg ServerConfig, handler http.Handler, opts ...ServerOption) *Server {
	def := DefaultServerConfig()
	if cfg.Addr == "" {
		cfg.Addr = def.Addr
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = def.ReadTimeout
	}
	if cfg.ReadHeaderTimeout <= 0 {
		cfg.ReadHeaderTimeout = def.ReadHeaderTimeout
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = def.WriteTimeout
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = def.IdleTimeout
	}
	if cfg.ShutdownTimeout <= 0 {
		cfg.ShutdownTimeout = def.ShutdownTimeout
	}
	if cfg.MaxHeaderBytes <= 0 {
		cfg.MaxHeaderBytes = def.MaxHeaderBytes
	}

	s := &Server{
		cfg:    cfg,
		logger: slog.Default(),
		httpSrv: &http.Server{
			Addr:              cfg.Addr,
			Handler:           handler,
			ReadTimeout:       cfg.ReadTimeout,
			ReadHeaderTimeout: cfg.ReadHeaderTimeout,
			WriteTimeout:      cfg.WriteTimeout,
			IdleTimeout:       cfg.IdleTimeout,
			MaxHeaderBytes:    cfg.MaxHeaderBytes,
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Run starts the HTTP server and all background workers, blocking until ctx is cancelled
// or a fatal error occurs. It then gracefully drains connections and runs cleanup hooks.
func (s *Server) Run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	errCh := make(chan error, 1+len(s.workers))
	var wg sync.WaitGroup

	for _, w := range s.workers {
		wg.Add(1)
		go func(w namedWorker) {
			defer wg.Done()
			if err := w.fn(runCtx); err != nil && !errors.Is(err, context.Canceled) {
				errCh <- fmt.Errorf("worker %s: %w", w.name, err)
			}
		}(w)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		s.logger.Info("http server listening", "addr", s.cfg.Addr)
		if err := s.httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("http server: %w", err)
		}
	}()

	var runErr error
	select {
	case <-ctx.Done():
	case err := <-errCh:
		runErr = err
		cancel()
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
	defer shutdownCancel()

	if err := s.httpSrv.Shutdown(shutdownCtx); err != nil {
		_ = s.httpSrv.Close()
		runErr = errors.Join(runErr, fmt.Errorf("http shutdown: %w", err))
	}

	cancel()
	wg.Wait()

	for i := len(s.cleanups) - 1; i >= 0; i-- {
		c := s.cleanups[i]
		if err := c.fn(); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("cleanup %s: %w", c.name, err))
		}
	}

	return runErr
}

// RunUntilSignal runs the server until SIGINT or SIGTERM is received.
func (s *Server) RunUntilSignal() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return s.Run(ctx)
}
