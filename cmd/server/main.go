package main

import (
	"context"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"pasarela-entradas/internal/config"
	"pasarela-entradas/internal/handler"
	"pasarela-entradas/internal/repository"
	"pasarela-entradas/internal/service"
)

func main() {
	cfg := config.Cargar()

	// 1. Configurar Pool de conexiones PostgreSQL
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("Error al parsear DATABASE_URL: %v", err)
	}
	poolMax := min(max(cfg.PoolMax, 1), math.MaxInt32)
	poolCfg.MaxConns = int32(poolMax) // #nosec G115 -- acotado a [1, math.MaxInt32]
	poolCfg.MinConns = 5
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.MaxConnLifetime = 1 * time.Hour

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.PoolTimeoutSec)*time.Second)
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	cancel()
	if err != nil {
		log.Fatalf("No se pudo conectar a PostgreSQL: %v\n- ¿Está activo el servicio de PostgreSQL?\n- ¿Verificaste las credenciales en .env?", err)
	}
	defer pool.Close()

	if err := pool.Ping(context.Background()); err != nil {
		log.Printf("Advertencia de conexión a BD: %v (asegúrate de que PostgreSQL esté corriendo)", err)
	}

	// 2. Instanciar Servicios del Núcleo (Redis si REDIS_URL está configurado, o memoria local)
	var sala service.GestorSala
	var limiteIP service.Limitador
	var rdb *redis.Client
	backendEstado := "memoria local"

	if cfg.RedisURL != "" {
		opt, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			log.Fatalf("Error al parsear REDIS_URL: %v", err)
		}
		opt.PoolSize = max(cfg.PoolMax, 20)
		opt.DialTimeout = 3 * time.Second
		opt.ReadTimeout = 2 * time.Second
		opt.WriteTimeout = 2 * time.Second

		rdb = redis.NewClient(opt)
		pingCtx, pingCancel := context.WithTimeout(context.Background(), 3*time.Second)
		err = rdb.Ping(pingCtx).Err()
		pingCancel()
		if err != nil {
			log.Fatalf("No se pudo conectar a Redis: %v", err)
		}
		defer func() { _ = rdb.Close() }()

		sala = service.NuevaSalaEsperaRedis(rdb, cfg.SalaAdmitidosPorSeg, cfg.PaseMinutos, cfg.Secreto)
		limiteIP = service.NuevoLimitadorRedis(rdb, cfg.LimitePeticiones, cfg.VentanaSegundos)
		backendEstado = "Redis distribuido"
	} else {
		sala = service.NuevaSalaEspera(cfg.SalaAdmitidosPorSeg, cfg.PaseMinutos, cfg.Secreto)
		limiteIP = service.NuevoLimitador(cfg.LimitePeticiones, cfg.VentanaSegundos)
	}

	simulador := service.NuevaPasarela(cfg.PagoLatenciaMs)
	culqi := service.NuevoCulqiService(cfg.CulqiSecretKey)
	pasarela := service.NuevoGestorPasarela(culqi, simulador, cfg.ProveedorPago)
	entradas := service.NuevoServicioEntradas(cfg.Secreto)
	metricas := service.NuevasMetricas()

	// 3. Goroutine para el motor de admisión de la sala virtual
	stopSala := make(chan struct{})
	go sala.IniciarAdmitidor(stopSala)

	// 4. Repositorio y Handlers HTTP
	repo := repository.NuevoRepositorio(pool, cfg.ModoReserva, cfg.ReservaMinutos, cfg.MaxEntradasCliente)
	router := handler.NuevoRouter(handler.DependenciasRouter{
		Cfg:       cfg,
		Repo:      repo,
		Sala:      sala,
		Pasarela:  pasarela,
		Simulador: simulador,
		LimiteIP:  limiteIP,
		Entradas:  entradas,
		Metricas:  metricas,
		StaticDir: "./static",
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Puerto,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	log.Printf("Servidor de alta concurrencia en Go iniciado en http://localhost:%s", cfg.Puerto)
	log.Printf("Modo de reserva: %s | Estado sala/antibots: %s | Antibots: %v | Admitidos/seg: %d", cfg.ModoReserva, backendEstado, cfg.Antibots, cfg.SalaAdmitidosPorSeg)

	// Manejo de apagado elegante (Graceful Shutdown)
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
		<-sigChan

		log.Println("Señal de apagado recibida. Deteniendo servicios...")
		close(stopSala)

		shutdownCtx, sCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer sCancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("Error durante el cierre del servidor: %v", err)
		}
	}()

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Fallo crítico en el servidor HTTP: %v", err)
	}
	log.Println("Servidor cerrado ordenadamente.")
}
